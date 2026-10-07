package controllers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// SlipVerifier is the single orchestrator for every slip the bot
// receives. Lifecycle:
//
//  1. webhook: a tenant sends an image, gozxing decodes a QR → we
//     persist a SlipVerification row (status=pending) and try EasySlip
//     once immediately. If EasySlip succeeds + receiver verifies +
//     amount matches an unpaid bill (or sum) → marked paid right away.
//     If EasySlip can't find the slip yet (bank not synced), we set
//     next_attempt_at = +10 min and leave the row pending.
//  2. retry worker: every minute it lists pending rows whose
//     next_attempt_at has passed, runs the same logic, advances the
//     timer. After deadline_at (creation + 1h) the row is marked
//     `failed_final` and the tenant gets a sorry-please-DM-owner ack.
//
// Split-pay: when amount > smallest unpaid bill, we try to clear the
// oldest N bills whose sum exactly equals the slip amount. This handles
// "tenant paid for March + April with one slip" cleanly.
type SlipVerifier struct {
	EasySlip      *helpers.EasySlipClient
	Bills         *repositories.BillRepository
	BillTemplates *repositories.BillTemplateRepository
	Slips         *repositories.SlipVerificationRepository
	Users         *repositories.ApartmentLineUserRepository
	Settings      *repositories.ApartmentLineSettingsRepository
	// Profiles supplies the shared apartment identity+payment profile that the
	// bill template inherits its bank/PromptPay from. Required for the wrong-
	// receiver check to see the account details after they moved to the profile.
	Profiles *repositories.ApartmentProfileRepository
	// Finance mirrors a closed bill into the accounting ledger. Every OTHER
	// path that marks a bill paid (owner MarkPaid, slip manual-approve) syncs
	// the bill's FinanceEntry to "paid"; without this the auto-verified slip
	// path left the entry stuck at "pending" — the bill read as paid in bill
	// history while the money never showed up as income on the finance page.
	Finance *repositories.FinanceRepository
	// Apartments supplies the penalty-terms fallback for bills without their
	// own due/penalty snapshot (resolveBillPenaltyTerms). Without it the
	// matcher computed penalty 0 for such bills while every tenant-facing
	// surface showed the apartment-fallback fee — a tenant paying exactly
	// base+penalty was then told they OVERPAID by the penalty. nil degrades
	// to raw snapshot fields (legacy behavior).
	Apartments *repositories.ApartmentRepository
}

// SlipIntake is the input to NewSlipReceived — all the context we
// captured from the webhook event before kicking off verification.
type SlipIntake struct {
	OwnerID     bson.ObjectID
	ApartmentID bson.ObjectID
	RoomID      bson.ObjectID
	LineUserID  string
	MessageID   string // LINE message ID — dedupes redelivery
	QRPayload   string // already-decoded QR text from the slip image
	ImageData   []byte // raw slip image bytes — kept for manual review
	ImageMime   string // image MIME type ("image/jpeg", "image/png")
	AccessToken string // channel token for pushing the ack
}

const (
	slipRetryInterval = 10 * time.Minute
	slipMaxLifetime   = 1 * time.Hour
	// persistTimeout bounds the DETACHED writes that record an attempt's
	// outcome. Detached because these writes record money that has already
	// moved — see persistFinal. Short, because they're single-document updates.
	persistTimeout = 10 * time.Second

	// Retry-worker budgets. A single attempt can cost TWO EasySlip calls (QR
	// then image, each with a 20s HTTP timeout) plus bill + ledger writes, so
	// each row gets its own budget and the batch is bounded by a wall clock.
	// slipTickBudget stays under the worker's 1-minute tick interval so ticks
	// never overlap; the batch is small because per-row cost roughly doubled
	// when the image fallback became unconditional.
	slipRetryBatch = 8
	slipRowBudget  = 55 * time.Second
	slipTickBudget = 50 * time.Second
)

// ─── Dry-run (owner-side testing) ───────────────────────────────────────────

// SlipDryRunResult is the structured analysis returned to the testing UI.
// Nothing is persisted; bills are not marked paid. Designed so the
// frontend can render each section without further computation.
type SlipDryRunResult struct {
	QRFound      bool   `json:"qrFound"`
	QRPayload    string `json:"qrPayload,omitempty"`
	EasySlipOK   bool   `json:"easySlipOk"`
	EasySlipCode string `json:"easySlipCode,omitempty"`
	EasySlipErr  string `json:"easySlipError,omitempty"`

	Amount   float64            `json:"amount,omitempty"`
	TransRef string             `json:"transRef,omitempty"`
	Date     string             `json:"date,omitempty"`
	Sender   *helpers.SlipParty `json:"sender,omitempty"`
	Receiver *helpers.SlipParty `json:"receiver,omitempty"`

	ReceiverVerification struct {
		Configured bool   `json:"configured"`
		Valid      bool   `json:"valid"`
		Matched    string `json:"matched,omitempty"`
		Reason     string `json:"reason"`
	} `json:"receiverVerification"`

	BillMatch SlipDryRunBillMatch `json:"billMatch"`
}

// SlipDryRunBillMatch lists which bills WOULD be marked paid if this
// were a real slip. `Strategy` describes how the match was decided so
// the owner can sanity-check the logic.
type SlipDryRunBillMatch struct {
	RoomChecked     bool                    `json:"roomChecked"`
	Strategy        string                  `json:"strategy"` // "single" | "cumulative" | "overpay" | "partial" | "none"
	OverpaidAmount  float64                 `json:"overpaidAmount,omitempty"`
	MatchedBills    []SlipDryRunMatchedBill `json:"matchedBills"`
	PartialCredit   float64                 `json:"partialCredit,omitempty"`
	ResidualAfter   float64                 `json:"residualAfter,omitempty"`
	UnmatchedReason string                  `json:"unmatchedReason,omitempty"`
}

type SlipDryRunMatchedBill struct {
	ID         string  `json:"id"`
	BillNumber string  `json:"billNumber"`
	Month      int     `json:"month"`
	Year       int     `json:"year"`
	GrandTotal float64 `json:"grandTotal"`
	Status     string  `json:"status"`
	// PenaltyAmount is the live penalty at dry-run time so the
	// owner can sanity-check the expected total.
	PenaltyAmount float64 `json:"penaltyAmount,omitempty"`
	ExpectedTotal float64 `json:"expectedTotal,omitempty"`
}

// DryRun replays the entire pipeline (QR decode → EasySlip → receiver
// verify → bill match) against an uploaded image without persisting
// anything. Used by the owner-side testing page.
//
// `roomID` is optional — when zero, bill matching is skipped (the owner
// might just want to see what the slip says before picking a room).
func (s *SlipVerifier) DryRun(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	roomID bson.ObjectID,
	imageData []byte,
	mimeType string,
) (*SlipDryRunResult, error) {
	// MatchedBills starts as an EMPTY slice, never nil: a nil Go slice marshals
	// to JSON `null`, and this function has several early returns (no QR,
	// EasySlip failed, no room selected, no pending bills) that never reach a
	// match. The UI reads .length on it, so a null crashed the whole page —
	// running slip-test without picking a room was enough to trigger it.
	out := &SlipDryRunResult{}
	out.BillMatch.MatchedBills = []SlipDryRunMatchedBill{}

	payload, hasQR, err := helpers.DetectQRCode(imageData, mimeType)
	if err != nil {
		return nil, fmt.Errorf("qr decode: %w", err)
	}
	out.QRFound = hasQR
	out.QRPayload = payload

	// Image-only, matching the live path (see verifyWithFallback): ONE EasySlip
	// call per test instead of two. The old order asked by QR payload first and
	// fell back to the image, which billed twice for every chat-compressed slip
	// — and the image call is what actually succeeded.
	slip, verifyErr := s.EasySlip.VerifyByImage(ctx, imageData, mimeType)
	if verifyErr != nil {
		var esErr *helpers.EasySlipError
		if errors.As(verifyErr, &esErr) {
			out.EasySlipCode = esErr.Code
		}
		out.EasySlipErr = verifyErr.Error()
		return out, nil
	}
	out.EasySlipOK = true

	out.Amount = slip.Amount.Local.Amount
	if out.Amount == 0 {
		out.Amount = slip.Amount.Amount
	}
	out.TransRef = slip.TransRef
	out.Date = slip.Date
	sender := slip.Sender
	receiver := slip.Receiver
	out.Sender = &sender
	out.Receiver = &receiver

	// Dry run only: surface a config-load failure as "not configured" rather
	// than failing the whole preview — nothing is credited here, so the honest
	// worst case is a less informative slip-test result.
	expected, configured, cfgErr := s.expectedReceiver(ctx, ownerID, apartmentID)
	if cfgErr != nil {
		log.Printf("slip dry-run receiver-config load error apartment=%s: %v",
			apartmentID.Hex(), cfgErr)
	}
	verRes := helpers.VerifyReceiver(slip, expected)
	out.ReceiverVerification.Configured = configured
	out.ReceiverVerification.Valid = verRes.Valid
	out.ReceiverVerification.Matched = verRes.Matched
	out.ReceiverVerification.Reason = verRes.Reason

	// Bill matching is only meaningful when a room is provided.
	if roomID.IsZero() {
		out.BillMatch.Strategy = "none"
		return out, nil
	}
	out.BillMatch.RoomChecked = true

	pending, err := s.Bills.ListByRoom(ctx, ownerID, roomID, "pending", 24)
	if err != nil {
		return nil, fmt.Errorf("list pending bills: %w", err)
	}
	if len(pending) == 0 {
		out.BillMatch.Strategy = "none"
		out.BillMatch.UnmatchedReason = "no_pending_bills"
		return out, nil
	}
	// ListByRoom returns newest-first; reverse to oldest-first.
	oldest := make([]models.Bill, len(pending))
	for i, b := range pending {
		oldest[len(pending)-1-i] = b
	}

	// Mirror the live decision tree from matchAndApply. Penalty is
	// snapshot at dry-run time so the result reflects "what would
	// happen RIGHT NOW if this slip arrived" — including the apartment
	// penalty fallback for legacy bills, exactly like the live matcher.
	now := time.Now()
	var apt *models.Apartment
	if s.Apartments != nil {
		apt, _ = s.Apartments.GetOwned(ctx, ownerID, apartmentID)
	}
	penaltyByID := make(map[bson.ObjectID]float64, len(oldest))
	for _, b := range oldest {
		penaltyByID[b.ID] = billPenaltyNow(&b, apt, now)
	}

	// Strategies 1+2 — single-bill complete / forgiving. Walk oldest
	// first; the first non-skip / non-partial outcome wins.
	var partialPick *models.Bill
	var partialOutcome slipMatchOutcome
	for i := range oldest {
		b := oldest[i]
		outcome := decideSlipMatch(&b, out.Amount, penaltyByID[b.ID])
		switch outcome.Action {
		case slipMatchComplete:
			out.BillMatch.Strategy = "single"
			out.BillMatch.MatchedBills = []SlipDryRunMatchedBill{toMatched(b, penaltyByID[b.ID])}
			return out, nil
		case slipMatchPartial:
			if partialPick == nil {
				picked := b
				partialPick = &picked
				partialOutcome = outcome
			}
		}
	}

	// Strategy 3 — cumulative sum-of-residuals (multi-bill). Skips
	// bills already in partial-pay state so the math stays clean.
	// Shares cumulativeWindow with the live matcher so slip-test can never
	// predict a different set of bills than the real path would close.
	if start, end, ok := cumulativeWindow(oldest, penaltyByID, out.Amount); ok {
		out.BillMatch.Strategy = "cumulative"
		matched := make([]SlipDryRunMatchedBill, 0, end-start+1)
		for j := start; j <= end; j++ {
			matched = append(matched, toMatched(oldest[j], penaltyByID[oldest[j].ID]))
		}
		out.BillMatch.MatchedBills = matched
		return out, nil
	}

	// Strategy 3.5 — overpayment: slip exceeds the room's ENTIRE debt, so
	// every pending bill closes and the surplus is refundable. Mirrors the
	// live matcher exactly.
	if totalOwed := totalPendingResidual(oldest, penaltyByID); totalOwed > 0 && out.Amount > totalOwed+0.01 {
		out.BillMatch.Strategy = "overpay"
		out.BillMatch.OverpaidAmount = out.Amount - totalOwed
		matched := make([]SlipDryRunMatchedBill, 0, len(oldest))
		for i := range oldest {
			matched = append(matched, toMatched(oldest[i], penaltyByID[oldest[i].ID]))
		}
		out.BillMatch.MatchedBills = matched
		return out, nil
	}

	// Strategy 4 — partial-credit fallback. Same "last resort"
	// ordering as the live matcher.
	if partialPick != nil {
		out.BillMatch.Strategy = "partial"
		out.BillMatch.PartialCredit = partialOutcome.AmountCredited
		expected := effectiveExpectedTotal(partialPick, penaltyByID[partialPick.ID])
		out.BillMatch.ResidualAfter = expected - partialPick.PaidAmount - partialOutcome.AmountCredited
		out.BillMatch.MatchedBills = []SlipDryRunMatchedBill{toMatched(*partialPick, penaltyByID[partialPick.ID])}
		return out, nil
	}

	out.BillMatch.Strategy = "none"
	out.BillMatch.UnmatchedReason = "amount_no_match"
	return out, nil
}

func toMatched(b models.Bill, currentPenalty float64) SlipDryRunMatchedBill {
	expected := effectiveExpectedTotal(&b, currentPenalty)
	return SlipDryRunMatchedBill{
		ID:            b.ID.Hex(),
		BillNumber:    b.BillNumber,
		Month:         b.Month,
		Year:          b.Year,
		GrandTotal:    b.GrandTotal,
		Status:        string(b.Status),
		PenaltyAmount: currentPenalty,
		ExpectedTotal: expected,
	}
}

// FeatureEnabled reports whether the apartment has opted in to the
// paid auto-verify feature. Reads the bill template (best-effort) and
// returns false when missing/disabled. The webhook calls this BEFORE
// kicking off the verification pipeline so disabled apartments fall
// through to the simple ack path with no EasySlip API calls.
func (s *SlipVerifier) FeatureEnabled(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) bool {
	if s == nil || s.BillTemplates == nil {
		return false
	}
	tpl, err := s.BillTemplates.GetByApartment(ctx, ownerID, apartmentID)
	if err != nil || tpl == nil {
		return false
	}
	return tpl.SlipVerifyEnabled
}

// NewSlipReceived persists the slip + runs the first verification
// attempt. Caller (webhook) doesn't wait for the outcome — pushing the
// LINE ack happens inside, async-relative to the webhook ack.
//
// Returns (created, error). `created=false` means we'd already seen
// this LINE message — webhook redelivery — so we silently skip.
func (s *SlipVerifier) NewSlipReceived(ctx context.Context, in SlipIntake) (bool, error) {
	now := time.Now().UTC()
	row := &models.SlipVerification{
		OwnerID:       in.OwnerID,
		ApartmentID:   in.ApartmentID,
		RoomID:        in.RoomID,
		LineUserID:    in.LineUserID,
		MessageID:     in.MessageID,
		QRPayload:     in.QRPayload,
		SlipImageData: in.ImageData,
		SlipImageMime: in.ImageMime,
		Status:        models.SlipPending,
		LastAttemptAt: now,
		NextAttemptAt: now.Add(slipRetryInterval),
		DeadlineAt:    now.Add(slipMaxLifetime),
	}
	if err := s.Slips.Create(ctx, row); err != nil {
		if errors.Is(err, repositories.ErrDuplicate) {
			return false, nil
		}
		return false, fmt.Errorf("slip create: %w", err)
	}

	// Receipt ack so the tenant always knows the slip arrived. The
	// follow-up message (verified / unmatched / wrong receiver / final
	// fail) comes later from tryVerify or the retry worker. We don't
	// push anything between this ack and the terminal outcome — silent
	// retries every 10 min, by design.
	s.pushAck(ctx, in.AccessToken, in.LineUserID,
		"ขอบคุณค่ะ ได้รับสลิปแล้ว 🧾\nระบบกำลังตรวจสอบรายการให้ค่ะ")

	// First verification attempt. Failures here just leave the row
	// pending for the worker to retry — no error bubbled up.
	s.tryVerify(ctx, row, in.AccessToken)
	return true, nil
}

// TickRetries scans for pending rows due for another attempt and runs
// verification on each. Worker calls this every minute.
func (s *SlipVerifier) TickRetries(ctx context.Context) {
	now := time.Now().UTC()
	rows, err := s.Slips.ListReadyForRetry(ctx, now, slipRetryBatch)
	if err != nil {
		log.Printf("slip retry list error: %v", err)
		return
	}

	// Each row gets its OWN budget, and the batch stops on a wall clock rather
	// than by running rows against an expiring shared context. The old shape —
	// one 45s context spanning up to 20 rows — meant a slow first half ran the
	// rest against a dead context: every call failed instantly, the failure
	// looked "retriable", and the write that advances next_attempt_at was
	// dropped, so those rows came back 60s later instead of 10 minutes later.
	// Leaving a row genuinely untouched is strictly better than burning it.
	deadline := time.Now().Add(slipTickBudget)
	for i := range rows {
		if time.Now().After(deadline) {
			log.Printf("slip retry tick out of budget — deferring %d row(s) to the next tick",
				len(rows)-i)
			return
		}
		row := &rows[i]
		rowCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), slipRowBudget)
		token := s.lookupAccessToken(rowCtx, row.OwnerID, row.ApartmentID)
		if token == "" {
			// No LINE creds — can't push outcome message. Still try
			// EasySlip so we can mark bills paid, but skip ack push.
		}
		s.tryVerify(rowCtx, row, token)
		cancel()
	}
}

// verifyWithFallback asks EasySlip using the slip IMAGE — one call, one credit.
//
// IMAGE-ONLY BY DESIGN (owner decision 2026-07-20: "keep only image verify to
// reduce credit use"). EasySlip bills per call, and the previous order — QR
// payload first, then image on failure — cost TWO credits per attempt while
// adding nothing: LINE recompresses forwarded slips, so the embedded
// verification QR is rejected with "invalid_image" essentially every time, and
// production logs show the image call succeeding immediately after. EasySlip
// re-reads the QR off the image itself, so the image path is a strict superset
// of what the payload path could tell us.
//
// The decoded QR payload remains the fallback for rows with NO stored image
// (older rows, or images swept by the 14-day purge) — otherwise those become
// unverifiable. That path costs the same single call.
func (s *SlipVerifier) verifyWithFallback(
	ctx context.Context,
	qrPayload string,
	image []byte,
	mime string,
) (*helpers.SlipData, error) {
	if len(image) > 0 {
		return s.EasySlip.VerifyByImage(ctx, image, mime)
	}
	if qrPayload != "" {
		return s.EasySlip.VerifyByQR(ctx, qrPayload)
	}
	// Nothing to verify at all. Return an error rather than (nil, nil), which
	// would nil-deref in the caller.
	return nil, errors.New("slip has neither an image nor a QR payload")
}

// tryVerify is the single-attempt path used by both first-call and
// retry. It mutates `row` in place AND persists changes; pushes a LINE
// reply when the row reaches a terminal status.
func (s *SlipVerifier) tryVerify(
	ctx context.Context,
	row *models.SlipVerification,
	accessToken string,
) {
	row.Attempts++
	row.LastAttemptAt = time.Now().UTC()

	slip, err := s.verifyWithFallback(ctx, row.QRPayload, row.SlipImageData, row.SlipImageMime)
	if err != nil {
		s.handleVerifyError(ctx, row, err, accessToken)
		return
	}

	// EasySlip succeeded — capture identifying fields for owner review
	// regardless of downstream outcome.
	row.Amount = slip.Amount.Local.Amount
	if row.Amount == 0 {
		row.Amount = slip.Amount.Amount
	}
	row.TransRef = slip.TransRef
	if slip.Receiver.Account.Name.TH != "" {
		row.ReceiverName = slip.Receiver.Account.Name.TH
	} else {
		row.ReceiverName = slip.Receiver.Account.Name.EN
	}

	// Receiver-account check. A LOAD FAILURE must never be mistaken for "no
	// receiver configured" — that would skip the check entirely and credit a
	// slip paid to a stranger. Treat it as a transient error so the slip stays
	// pending and retries with a working DB read.
	expected, hasConfig, cfgErr := s.expectedReceiver(ctx, row.OwnerID, row.ApartmentID)
	if cfgErr != nil {
		log.Printf("slip receiver-config load error apartment=%s slip=%s: %v",
			row.ApartmentID.Hex(), row.ID.Hex(), cfgErr)
		s.handleVerifyError(ctx, row, cfgErr, accessToken)
		return
	}
	verResult := helpers.VerifyReceiver(slip, expected)
	if hasConfig && !verResult.Valid {
		row.Status = models.SlipVerifiedWrongReceiver
		row.VerifyReason = verResult.Reason
		s.persistFinal(ctx, row)
		// Deliberately SILENT to the tenant. The system couldn't confirm this
		// payment, so it goes to the owner's ตรวจสอบสลิป queue — the owner's
		// approve/reject is what notifies the tenant (SlipReviewController.
		// notifyTenant). Auto-messaging a "failure" here alarms tenants over
		// what is often just a misconfigured receiving account.
		return
	}

	// Duplicate guard: if this exact bank transaction was already credited by
	// an earlier slip, never credit it again — one payment must not close two
	// bills. Mark it duplicate and reassure the tenant it's already recorded.
	// Fail CLOSED: if we can't run the duplicate check we must not credit. The
	// old `derr == nil && dup` silently DISABLED the guard on a Mongo hiccup —
	// exactly when a retry storm makes double-sends most likely.
	dup, derr := s.Slips.HasCreditedDuplicate(
		ctx, row.OwnerID, row.ApartmentID, row.TransRef, row.QRPayload, row.ID)
	if derr != nil {
		log.Printf("slip dedupe-check error apartment=%s slip=%s: %v",
			row.ApartmentID.Hex(), row.ID.Hex(), derr)
		s.handleVerifyError(ctx, row, derr, accessToken)
		return
	}
	if dup {
		row.Status = models.SlipDuplicate
		row.VerifyReason = "duplicate_trans_ref"
		s.persistFinal(ctx, row)
		s.pushAck(ctx, accessToken, row.LineUserID,
			"สลิปนี้ได้รับและยืนยันยอดไปแล้วก่อนหน้านี้ค่ะ ✅\nไม่ต้องส่งซ้ำนะคะ ขอบคุณค่ะ 🙏")
		return
	}

	// Last line of defence before money moves: claim the row. If a previous
	// attempt already credited bills but died before recording the outcome,
	// the claim is already set and we must NOT credit again — hand it to the
	// owner's queue instead. Detached, because losing this write is precisely
	// what the claim exists to prevent.
	cctx, ccancel := context.WithTimeout(context.WithoutCancel(ctx), persistTimeout)
	claimed, cerr := s.Slips.ClaimForCredit(cctx, row.ID)
	ccancel()
	if cerr != nil {
		log.Printf("slip credit-claim error apartment=%s slip=%s: %v",
			row.ApartmentID.Hex(), row.ID.Hex(), cerr)
		s.handleVerifyError(ctx, row, cerr, accessToken)
		return
	}
	if !claimed {
		log.Printf("slip credit-claim already held — refusing to re-credit apartment=%s slip=%s transRef=%s",
			row.ApartmentID.Hex(), row.ID.Hex(), row.TransRef)
		row.Status = models.SlipVerifiedUnmatched
		row.VerifyReason = "credit_already_attempted_needs_review"
		s.persistFinal(ctx, row)
		// Silent to the tenant — we genuinely don't know what was credited.
		return
	}

	// Multi-strategy bill matching (full / forgiving / partial / multi).
	result, err := s.matchAndApply(ctx, row.OwnerID, row.ApartmentID, row.RoomID, row.Amount, time.Now())
	if err != nil {
		log.Printf("slip match-pay error apartment=%s slip=%s: %v",
			row.ApartmentID.Hex(), row.ID.Hex(), err)
		// Money may ALREADY have moved before the error (multi-bill matching
		// closes bills one at a time). Record whatever closed so the transRef is
		// visible to the duplicate guard, and flag it for the owner instead of
		// pretending the slip did nothing.
		if result != nil && len(result.PaidBillIDs) > 0 {
			row.Status = models.SlipVerifiedPaid
			row.PaidBillIDs = result.PaidBillIDs
			row.VerifyReason = fmt.Sprintf("partial_apply_error_%d_bills", len(result.PaidBillIDs))
			row.LastError = err.Error()
			s.persistFinal(ctx, row)
			// Silent to the tenant: we don't know the true remaining balance
			// here, so a confident number would be a lie. Owner reconciles.
			return
		}
	}

	// Three terminal outcomes:
	//   1. fully closed one-or-more bills → SlipVerifiedPaid
	//   2. partial credit on one bill     → SlipVerifiedPaid (the
	//      slip itself succeeded; the bill just isn't done yet)
	//   3. nothing matched                → SlipVerifiedUnmatched
	if result != nil && len(result.PaidBillIDs) > 0 {
		row.Status = models.SlipVerifiedPaid
		row.PaidBillIDs = result.PaidBillIDs
		if result.OverpaidAmount > 0 {
			// Overpay: bills are settled AND the tenant is owed change. Both
			// sides hear the number — the row for the owner's history, the
			// ack for the tenant.
			row.OverpaidAmount = result.OverpaidAmount
			row.VerifyReason = fmt.Sprintf("matched_%d_bills_overpaid", len(result.PaidBillIDs))
			s.persistFinal(ctx, row)
			s.pushAck(ctx, accessToken, row.LineUserID,
				s.buildOverpaidMessage(row.Amount, result.OverpaidAmount, len(result.PaidBillIDs)))
			return
		}
		row.VerifyReason = fmt.Sprintf("matched_%d_bills", len(result.PaidBillIDs))
		s.persistFinal(ctx, row)
		s.pushAck(ctx, accessToken, row.LineUserID,
			s.buildPaidMessage(row.Amount, len(result.PaidBillIDs)))
		return
	}
	if result != nil && result.PartialBillID != nil {
		// NOT SlipVerifiedPaid: the money arrived but the bill is still open.
		// Filing it as "paid" put it in the ดำเนินการแล้ว tab, so only the tenant
		// ever learned there was a residual. SlipPartialCredit puts it in the
		// owner's queue — and is still counted by the transRef duplicate guard,
		// because money genuinely was credited.
		row.Status = models.SlipPartialCredit
		row.PaidBillIDs = []bson.ObjectID{*result.PartialBillID}
		row.VerifyReason = "partial_credit"
		s.persistFinal(ctx, row)
		s.pushAck(ctx, accessToken, row.LineUserID,
			s.buildPartialMessage(result.CreditedAmount, result.ResidualAfter))
		return
	}

	row.Status = models.SlipVerifiedUnmatched
	row.VerifyReason = "amount_no_match"
	s.persistFinal(ctx, row)
	// Silent — see the wrong-receiver note above. The amount didn't match a
	// pending bill, so the owner decides in ตรวจสอบสลิป and that decision is
	// what reaches the tenant.
}

// handleVerifyError decides whether to retry (transient: slip_not_found,
// rate_limit) or mark final (anything else). On retry we just bump the
// counters; on final we push the sorry message.
func (s *SlipVerifier) handleVerifyError(
	ctx context.Context,
	row *models.SlipVerification,
	err error,
	accessToken string,
) {
	row.LastError = err.Error()
	now := time.Now().UTC()
	retriable := helpers.IsRetriable(err)
	beforeDeadline := now.Before(row.DeadlineAt)

	if retriable && beforeDeadline {
		row.NextAttemptAt = now.Add(slipRetryInterval)
		// Detached + error-checked. This write is what pushes next_attempt_at
		// forward; silently losing it (the old `_ =` against an expired tick
		// context) left the row due in the past, so it sorted to the FRONT of
		// the next tick and retried every 60s forever instead of every 10m.
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), persistTimeout)
		defer cancel()
		if err := s.Slips.UpdateAfterAttempt(wctx, row.ID, bson.M{
			"attempts":        row.Attempts,
			"last_attempt_at": row.LastAttemptAt,
			"next_attempt_at": row.NextAttemptAt,
			"last_error":      row.LastError,
		}); err != nil {
			log.Printf("slip persist-retry error id=%s: %v", row.ID.Hex(), err)
		}
		// Silent on retries — tenant only hears back on a terminal
		// outcome (paid / unmatched / wrong receiver / final fail).
		// The image-arrival ack from the webhook already confirmed
		// receipt, so silence here just means "still working on it".
		return
	}

	row.Status = models.SlipFailedFinal
	row.VerifyReason = row.LastError
	s.persistFinal(ctx, row)
	// Silent — a verification failure is an US problem, not the tenant's. The
	// slip lands in the owner's ตรวจสอบสลิป queue; the owner's approve/reject
	// notifies the tenant. (The receipt ack already told them it arrived.)
}

// persistFinal writes the terminal status + paid bill list + settled_at.
func (s *SlipVerifier) persistFinal(ctx context.Context, row *models.SlipVerification) {
	now := time.Now().UTC()
	row.SettledAt = &now
	update := bson.M{
		"status":          row.Status,
		"amount":          row.Amount,
		"trans_ref":       row.TransRef,
		"receiver_name":   row.ReceiverName,
		"verify_reason":   row.VerifyReason,
		"last_error":      row.LastError,
		"attempts":        row.Attempts,
		"last_attempt_at": row.LastAttemptAt,
		"next_attempt_at": row.LastAttemptAt, // freeze
		"paid_bill_ids":   row.PaidBillIDs,
		"settled_at":      now,
	}
	// The image is retained for every terminal state (auto-paid included) so
	// the owner can review the slip history under "ดำเนินการแล้ว". The 90-day
	// TTL on the row sweeps the bytes eventually.
	//
	// DETACHED CONTEXT, deliberately: by the time we get here money has often
	// already moved (bills credited). If this write is dropped because the
	// worker's tick budget expired, the row stays `pending` with its old
	// next_attempt_at and the retry re-credits the same bank transfer. A write
	// that records money must not be cancellable by an unrelated batch timeout.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), persistTimeout)
	defer cancel()
	if err := s.Slips.UpdateAfterAttempt(wctx, row.ID, update); err != nil {
		log.Printf("slip persist-final error id=%s: %v", row.ID.Hex(), err)
	}
}

// expectedReceiver loads the apartment's bill template and builds the
// ReceiverConfig used for matching. Returns hasConfig=false when no
// payment-verification fields are set — caller then SKIPS the receiver
// check (backwards-compat with apartments that haven't onboarded the
// new fields).
//
// CRITICAL: "not configured" and "couldn't load the config" MUST stay distinct.
// A read error returns a non-nil error so the caller can retry; collapsing it
// into hasConfig=false would SKIP the wrong-receiver check and auto-credit a
// slip paid into someone else's account. This matters more since the shared
// apartment profile landed: the migration CLEARED the bank/PromptPay fields off
// the template, so the profile is now the only source for them — one failed
// profile read used to blank the entire receiver identity.
func (s *SlipVerifier) expectedReceiver(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) (helpers.ReceiverConfig, bool, error) {
	tpl, err := s.BillTemplates.GetByApartment(ctx, ownerID, apartmentID)
	if err != nil {
		if !errors.Is(err, repositories.ErrNotFound) {
			return helpers.ReceiverConfig{}, false, err
		}
		tpl = nil // genuinely absent — treat as unconfigured, not as a failure
	}
	if tpl == nil {
		return helpers.ReceiverConfig{}, false, nil
	}
	// The bank/PromptPay fields live on the shared apartment profile now; inherit
	// them so the wrong-receiver check still has the account details. A missing
	// profile is fine (nothing to inherit); a failed READ is not — see above.
	if s.Profiles != nil {
		prof, perr := s.Profiles.GetByApartment(ctx, ownerID, apartmentID)
		if perr != nil && !errors.Is(perr, repositories.ErrNotFound) {
			return helpers.ReceiverConfig{}, false, perr
		}
		if prof != nil {
			tpl.MergeProfile(prof)
		}
	}
	cfg := helpers.ReceiverConfig{
		BankID:          strings.TrimSpace(tpl.BankID),
		AccountNumber:   strings.TrimSpace(tpl.BankAccountNumber),
		AccountNameTH:   strings.TrimSpace(tpl.BankAccountName),
		AccountNameEN:   strings.TrimSpace(tpl.BankAccountNameEn),
		PromptPayID:     strings.TrimSpace(tpl.PromptPayID),
		PromptPayIDKind: strings.TrimSpace(tpl.PromptPayIDKind),
	}
	configured := cfg.BankID != "" || cfg.AccountNumber != "" || cfg.PromptPayID != "" ||
		cfg.AccountNameTH != "" || cfg.AccountNameEN != ""
	return cfg, configured, nil
}

// slipMatchResult is the outcome from matchAndApply — what happened
// to the slip plus context for the ack message + persistence.
type slipMatchResult struct {
	// PaidBillIDs lists bills the slip closed (status → paid).
	PaidBillIDs []bson.ObjectID
	// PartialBillID is set when the slip was credited as a partial
	// payment toward one bill (NOT closed). The CreditedAmount went
	// into that bill's paid_amount; ResidualAfter is what's left.
	// A tenant paying grandTotal while a penalty is outstanding
	// lands here — the system never silently waives the fee.
	PartialBillID  *bson.ObjectID
	CreditedAmount float64
	ResidualAfter  float64
	// OverpaidAmount is the surplus when the slip exceeded EVERYTHING the
	// room owed: all pending bills were closed and this much is refundable.
	OverpaidAmount float64
}

// syncFinancePaid mirrors a bill's payment state into its FinanceEntry, so an
// auto-verified slip lands on the finance page exactly like an owner-approved
// one. Delegates to the shared syncBillFinance (finance_sync.go) so the slip
// path, the owner MarkPaid path and the manual-approve path can't drift — and
// so a collected late penalty reaches the ledger from every one of them.
func (s *SlipVerifier) syncFinancePaid(
	ctx context.Context,
	ownerID bson.ObjectID,
	bill *models.Bill,
) {
	syncBillFinance(ctx, s.Finance, ownerID, bill, time.Now().UTC())
}

// matchAndApply applies a slip amount against the room's pending
// bills using the multi-strategy decision tree from slip_match.go.
//
// Search order, stopping on the FIRST single-bill hit:
//  1. Single-bill exact-residual (covers full pay + 2nd-slip-completes)
//  2. Multi-bill sum-of-residuals (cumulative split-pay)
//  3. Single-bill partial — slip < residual on the oldest pending
//  4. No match — returns empty result
//
// There is deliberately NO "forgiving" strategy. A tenant who pays only
// grandTotal while a penalty is outstanding lands in the PARTIAL case: the base
// is credited, the late fee stays owed, and a human decides whether to chase or
// waive it. The system never silently waives money. (An earlier version of this
// comment claimed a forgiving strategy existed — it never did. Don't add one
// without meaning to.)
//
// Multi-bill matching uses each bill's "effective residual" which
// equals (grandTotal + currentPenalty) when no prior payment has
// landed, or the locked expected_total - paid_amount when one has.
// We deliberately do NOT try forgiving variants across multiple
// bills — too many combinations, too easy to silently waive money.
//
// Returns slipMatchResult + error. An empty result with nil error
// means "no match" (caller writes unmatched status + sad ack).
func (s *SlipVerifier) matchAndApply(
	ctx context.Context,
	ownerID, apartmentID, roomID bson.ObjectID,
	amount float64,
	now time.Time,
) (*slipMatchResult, error) {
	if amount <= 0 {
		return &slipMatchResult{}, nil
	}
	pending, err := s.Bills.ListByRoom(ctx, ownerID, roomID, "pending", 24)
	if err != nil {
		return nil, err
	}
	if len(pending) == 0 {
		return &slipMatchResult{}, nil
	}
	// ListByRoom returns newest first; reverse to oldest-first for FIFO.
	oldest := make([]models.Bill, len(pending))
	for i, b := range pending {
		oldest[len(pending)-1-i] = b
	}

	// Penalty terms fallback: legacy bills (no due/penalty snapshot) must be
	// priced the way the tenant was billed — via the apartment settings.
	// Best-effort: a failed load degrades to raw snapshot fields.
	var apt *models.Apartment
	if s.Apartments != nil {
		apt, _ = s.Apartments.GetOwned(ctx, ownerID, apartmentID)
	}

	// Pre-compute current penalty per bill so we don't recompute
	// inside the decision loop. Captures a single "now" snapshot.
	penaltyByID := make(map[bson.ObjectID]float64, len(oldest))
	for _, b := range oldest {
		penaltyByID[b.ID] = billPenaltyNow(&b, apt, now)
	}

	// Single-bill matches share decideSlipMatch — walk the bills
	// and apply the FIRST non-skip outcome. Subtlety: partial is
	// a LAST resort. If a younger bill closes exactly while the
	// oldest would only see a partial, prefer closing the younger
	// one. We collect partial candidates and only fall back if no
	// "complete" / multi-bill match is found.
	type candidate struct {
		bill    models.Bill
		outcome slipMatchOutcome
	}
	var partialPick *candidate
	for _, b := range oldest {
		out := decideSlipMatch(&b, amount, penaltyByID[b.ID])
		switch out.Action {
		case slipMatchComplete:
			// First "complete" wins. Apply and return.
			updated, err := s.Bills.ApplyPayment(ctx, ownerID, b.ID, out.Payment)
			if err != nil {
				return nil, fmt.Errorf("apply payment bill=%s: %w", b.ID.Hex(), err)
			}
			s.syncFinancePaid(ctx, ownerID, updated)
			return &slipMatchResult{
				PaidBillIDs: []bson.ObjectID{updated.ID},
			}, nil
		case slipMatchPartial:
			// Hold onto the OLDEST partial — only fall back to this
			// after multi-bill matching fails. We're walking oldest
			// first, so the first partial we see is the right one.
			if partialPick == nil {
				picked := b
				picked.PaidAmount = b.PaidAmount // value copy already
				outCopy := out
				partialPick = &candidate{bill: picked, outcome: outCopy}
			}
		}
	}

	// Strategy 3 — multi-bill cumulative sum-of-residuals. Tenant
	// paid for two bills with one slip. Only meaningful for bills
	// with NO prior partial payment (otherwise the math gets weird;
	// owner can mop those up manually).
	// Window is [start,end] INCLUSIVE and may not begin at 0 — a partially-paid
	// bill breaks the run, and closing a bill the sum excluded would credit it
	// with money that never covered it. See cumulativeWindow.
	if start, end, ok := cumulativeWindow(oldest, penaltyByID, amount); ok {
		paidIDs := make([]bson.ObjectID, 0, end-start+1)
		for j := start; j <= end; j++ {
			bb := oldest[j]
			expected := effectiveExpectedTotal(&bb, penaltyByID[bb.ID])
			updated, err := s.Bills.ApplyPayment(ctx, ownerID, bb.ID,
				repositories.BillPayment{
					AmountToCredit:    expected - bb.PaidAmount,
					LockExpectedTotal: expected,
					MarkPaid:          true,
				})
			if err != nil {
				// Return the bills we ALREADY closed alongside the error.
				// Discarding them would leave real money credited while the
				// slip records "unmatched" — the transRef never becomes
				// visible to the duplicate guard, so a re-send gets credited
				// a second time.
				return &slipMatchResult{PaidBillIDs: paidIDs},
					fmt.Errorf("apply payment (cumulative) bill=%s: %w", bb.ID.Hex(), err)
			}
			s.syncFinancePaid(ctx, ownerID, updated)
			paidIDs = append(paidIDs, updated.ID)
		}
		return &slipMatchResult{PaidBillIDs: paidIDs}, nil
	}

	// Strategy 3.5 — overpayment. The slip is bigger than EVERYTHING the
	// room owes, so there is no ambiguity about which bills it covers:
	// close them all and record the surplus. The surplus is credited onto
	// the LAST (newest) bill's paid_amount so the books show the money
	// actually received; the slip row carries OverpaidAmount so the owner
	// knows how much to hand back. Amounts between one bill's residual and
	// the total (with no exact cumulative fit) stay ambiguous and still go
	// to manual review.
	if totalOwed := totalPendingResidual(oldest, penaltyByID); totalOwed > 0 && amount > totalOwed+0.01 {
		surplus := amount - totalOwed
		paidIDs := make([]bson.ObjectID, 0, len(oldest))
		for j := range oldest {
			bb := oldest[j]
			expected := effectiveExpectedTotal(&bb, penaltyByID[bb.ID])
			credit := expected - bb.PaidAmount
			if credit < 0 {
				credit = 0
			}
			if j == len(oldest)-1 {
				credit += surplus
			}
			updated, err := s.Bills.ApplyPayment(ctx, ownerID, bb.ID,
				repositories.BillPayment{
					AmountToCredit:    credit,
					LockExpectedTotal: expected,
					MarkPaid:          true,
				})
			if err != nil {
				// Same recovery contract as the cumulative path: surface the
				// bills already closed so the duplicate guard sees this slip.
				return &slipMatchResult{PaidBillIDs: paidIDs, OverpaidAmount: surplus},
					fmt.Errorf("apply payment (overpay) bill=%s: %w", bb.ID.Hex(), err)
			}
			s.syncFinancePaid(ctx, ownerID, updated)
			paidIDs = append(paidIDs, updated.ID)
		}
		return &slipMatchResult{PaidBillIDs: paidIDs, OverpaidAmount: surplus}, nil
	}

	// Strategy 4 (fallback) — apply slip as a partial credit if we
	// found one earlier. This is intentionally LAST: we'd rather
	// close a bill outright than start a partial-pay state when an
	// alternative exists.
	if partialPick != nil {
		updated, err := s.Bills.ApplyPayment(ctx, ownerID, partialPick.bill.ID, partialPick.outcome.Payment)
		if err != nil {
			return nil, fmt.Errorf("apply partial payment bill=%s: %w", partialPick.bill.ID.Hex(), err)
		}
		// The bill stays PENDING, so the entry stays pending too — but the money
		// that did arrive must show up. syncBillFinance records it as
		// received_amount; without this a tenant who paid 500 of 800 left no
		// trace at all in accounting.
		s.syncFinancePaid(ctx, ownerID, updated)
		residual := effectiveExpectedTotal(updated, penaltyByID[updated.ID]) - updated.PaidAmount
		if residual < 0 {
			residual = 0
		}
		id := updated.ID
		return &slipMatchResult{
			PartialBillID:  &id,
			CreditedAmount: partialPick.outcome.AmountCredited,
			ResidualAfter:  residual,
		}, nil
	}

	return &slipMatchResult{}, nil
}

// buildPaidMessage tailors the "you're paid up" ack to how many bills
// got cleared. One-bill is the common case; multi-bill is the split-pay
// reverse direction (one slip clearing several months at once).
//
// Note: there's no "penalty waived" variant here. The system never
// auto-waives — when a tenant short-pays, the slip lands as PARTIAL
// instead and they see the residual to settle. Admin-initiated
// waivers happen via the BillController.WaivePenalty route, which
// doesn't push a tenant message at all (the next bill view shows
// the new state).
func (s *SlipVerifier) buildPaidMessage(amount float64, billCount int) string {
	if billCount == 1 {
		return fmt.Sprintf(
			"ยืนยันยอด %s บาทสำเร็จ ✅\nระบบอัปเดตสถานะบิลเป็นชำระแล้วเรียบร้อยค่ะ ขอบคุณมากนะคะ 🙏",
			formatBaht(amount))
	}
	return fmt.Sprintf(
		"ยืนยันยอด %s บาทสำเร็จ ✅\nระบบอัปเดต %d บิลเป็นชำระแล้วเรียบร้อยค่ะ ขอบคุณมากนะคะ 🙏",
		formatBaht(amount), billCount)
}

// buildOverpaidMessage confirms payment AND tells the tenant exactly how
// much extra they sent — the bill is settled, the change is theirs to
// collect from the owner.
func (s *SlipVerifier) buildOverpaidMessage(amount, overpaid float64, billCount int) string {
	billWord := "บิลเป็นชำระแล้ว"
	if billCount > 1 {
		billWord = fmt.Sprintf("%d บิลเป็นชำระแล้ว", billCount)
	}
	return fmt.Sprintf(
		"ยืนยันยอด %s บาทสำเร็จ ✅\n"+
			"ระบบอัปเดต%sเรียบร้อยค่ะ\n"+
			"💰 ยอดที่โอนเกินมา: %s บาท\n"+
			"กรุณาติดต่อผู้จัดการหอเพื่อรับเงินส่วนเกินคืนนะคะ 🙏",
		formatBaht(amount), billWord, formatBaht(overpaid))
}

// buildPartialMessage acknowledges a slip that didn't fully cover a
// bill. Tells the tenant what was credited and how much remains so
// they can send the next slip for exactly the right amount.
func (s *SlipVerifier) buildPartialMessage(credited, residual float64) string {
	return fmt.Sprintf(
		"ได้รับยอด %s บาทแล้วค่ะ ✅\n"+
			"ยังเหลือต้องชำระอีก %s บาท\n"+
			"กรุณาโอนยอดที่เหลือเพื่อปิดบิลค่ะ 🙏",
		formatBaht(credited), formatBaht(residual))
}

// pushAck sends a single text reply via LINE Push. Best-effort —
// failures are logged but never block downstream logic.
func (s *SlipVerifier) pushAck(
	ctx context.Context,
	accessToken, lineUserID, text string,
) {
	if strings.TrimSpace(accessToken) == "" || strings.TrimSpace(lineUserID) == "" {
		return
	}
	client := helpers.NewLineClient(accessToken)
	if err := client.Push(ctx, lineUserID, []helpers.LineMessage{helpers.LineTextMessage(text)}); err != nil {
		log.Printf("slip ack push error line=%s: %v", lineUserID, err)
	}
}

// lookupAccessToken fetches the LINE channel token for the apartment.
// Used by the retry worker, which doesn't carry the token in memory.
func (s *SlipVerifier) lookupAccessToken(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) string {
	settings, err := s.Settings.GetByApartment(ctx, ownerID, apartmentID)
	if err != nil || settings == nil {
		return ""
	}
	return strings.TrimSpace(settings.ChannelAccessToken)
}

// formatBaht — "1500.5" → "1,500.50". Used in tenant-facing messages.
func formatBaht(v float64) string {
	whole := int64(v)
	frac := int64(math.Round((v - float64(whole)) * 100))
	if frac < 0 {
		frac = -frac
	}
	s := fmt.Sprintf("%d", whole)
	// Thousands separator.
	n := len(s)
	if n > 3 {
		var b strings.Builder
		first := n % 3
		if first > 0 {
			b.WriteString(s[:first])
			if n > first {
				b.WriteByte(',')
			}
		}
		for i := first; i < n; i += 3 {
			b.WriteString(s[i : i+3])
			if i+3 < n {
				b.WriteByte(',')
			}
		}
		s = b.String()
	}
	return fmt.Sprintf("%s.%02d", s, frac)
}
