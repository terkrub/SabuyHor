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
	AccessToken string // channel token for pushing the ack
}

const (
	slipRetryInterval = 10 * time.Minute
	slipMaxLifetime   = 1 * time.Hour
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

	Amount    float64 `json:"amount,omitempty"`
	TransRef  string  `json:"transRef,omitempty"`
	Date      string  `json:"date,omitempty"`
	Sender    *helpers.SlipParty `json:"sender,omitempty"`
	Receiver  *helpers.SlipParty `json:"receiver,omitempty"`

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
	RoomChecked   bool                       `json:"roomChecked"`
	Strategy      string                     `json:"strategy"`            // "single" | "cumulative" | "none"
	MatchedBills  []SlipDryRunMatchedBill    `json:"matchedBills"`
	UnmatchedReason string                   `json:"unmatchedReason,omitempty"`
}

type SlipDryRunMatchedBill struct {
	ID         string  `json:"id"`
	BillNumber string  `json:"billNumber"`
	Month      int     `json:"month"`
	Year       int     `json:"year"`
	GrandTotal float64 `json:"grandTotal"`
	Status     string  `json:"status"`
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
	out := &SlipDryRunResult{}

	payload, hasQR, err := helpers.DetectQRCode(imageData, mimeType)
	if err != nil {
		return nil, fmt.Errorf("qr decode: %w", err)
	}
	out.QRFound = hasQR
	out.QRPayload = payload
	if !hasQR {
		return out, nil
	}

	slip, err := s.EasySlip.VerifyByQR(ctx, payload)
	if err != nil {
		var esErr *helpers.EasySlipError
		if errors.As(err, &esErr) {
			out.EasySlipCode = esErr.Code
		}
		out.EasySlipErr = err.Error()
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

	expected, configured := s.expectedReceiver(ctx, ownerID, apartmentID)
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

	const eps = 0.01
	approxEq := func(a, b float64) bool {
		diff := a - b
		if diff < 0 {
			diff = -diff
		}
		return diff < eps
	}

	// Single-bill match.
	for _, b := range oldest {
		if approxEq(b.GrandTotal, out.Amount) {
			out.BillMatch.Strategy = "single"
			out.BillMatch.MatchedBills = []SlipDryRunMatchedBill{toMatched(b)}
			return out, nil
		}
	}
	// Cumulative-sum match (oldest N).
	sum := 0.0
	for i, b := range oldest {
		sum += b.GrandTotal
		if approxEq(sum, out.Amount) {
			out.BillMatch.Strategy = "cumulative"
			matched := make([]SlipDryRunMatchedBill, i+1)
			for j := 0; j <= i; j++ {
				matched[j] = toMatched(oldest[j])
			}
			out.BillMatch.MatchedBills = matched
			return out, nil
		}
		if sum > out.Amount+eps {
			break
		}
	}
	out.BillMatch.Strategy = "none"
	out.BillMatch.UnmatchedReason = "amount_no_match"
	return out, nil
}

func toMatched(b models.Bill) SlipDryRunMatchedBill {
	return SlipDryRunMatchedBill{
		ID:         b.ID.Hex(),
		BillNumber: b.BillNumber,
		Month:      b.Month,
		Year:       b.Year,
		GrandTotal: b.GrandTotal,
		Status:     string(b.Status),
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
	rows, err := s.Slips.ListReadyForRetry(ctx, now, 20)
	if err != nil {
		log.Printf("slip retry list error: %v", err)
		return
	}
	for i := range rows {
		row := &rows[i]
		token := s.lookupAccessToken(ctx, row.OwnerID, row.ApartmentID)
		if token == "" {
			// No LINE creds — can't push outcome message. Still try
			// EasySlip so we can mark bills paid, but skip ack push.
		}
		s.tryVerify(ctx, row, token)
	}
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

	slip, err := s.EasySlip.VerifyByQR(ctx, row.QRPayload)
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

	// Receiver-account check.
	expected, hasConfig := s.expectedReceiver(ctx, row.OwnerID, row.ApartmentID)
	verResult := helpers.VerifyReceiver(slip, expected)
	if hasConfig && !verResult.Valid {
		row.Status = models.SlipVerifiedWrongReceiver
		row.VerifyReason = verResult.Reason
		s.persistFinal(ctx, row)
		s.pushAck(ctx, accessToken, row.LineUserID,
			"พบสลิป แต่ระบบตรวจสอบแล้วผู้รับเงินไม่ตรงกับบัญชีของหอ 🤔\n"+
				"กรุณาตรวจสอบและติดต่อเจ้าของหอโดยตรงนะคะ")
		return
	}

	// Split-pay aware bill matching.
	paid, err := s.matchAndMarkPaid(ctx, row.OwnerID, row.RoomID, row.Amount)
	if err != nil {
		log.Printf("slip match-pay error apartment=%s slip=%s: %v",
			row.ApartmentID.Hex(), row.ID.Hex(), err)
	}
	if len(paid) == 0 {
		row.Status = models.SlipVerifiedUnmatched
		row.VerifyReason = "amount_no_match"
		s.persistFinal(ctx, row)
		s.pushAck(ctx, accessToken, row.LineUserID,
			fmt.Sprintf("ได้รับสลิปแล้วค่ะ ✅ ยอด %s บาท\n"+
				"แต่ยอดไม่ตรงกับบิลที่ค้างอยู่ เจ้าของหอจะตรวจสอบและอัปเดตให้นะคะ",
				formatBaht(row.Amount)))
		return
	}

	row.Status = models.SlipVerifiedPaid
	row.PaidBillIDs = paid
	row.VerifyReason = fmt.Sprintf("matched_%d_bills", len(paid))
	s.persistFinal(ctx, row)
	s.pushAck(ctx, accessToken, row.LineUserID,
		s.buildPaidMessage(row.Amount, len(paid)))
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
		_ = s.Slips.UpdateAfterAttempt(ctx, row.ID, bson.M{
			"attempts":        row.Attempts,
			"last_attempt_at": row.LastAttemptAt,
			"next_attempt_at": row.NextAttemptAt,
			"last_error":      row.LastError,
		})
		// Silent on retries — tenant only hears back on a terminal
		// outcome (paid / unmatched / wrong receiver / final fail).
		// The image-arrival ack from the webhook already confirmed
		// receipt, so silence here just means "still working on it".
		return
	}

	row.Status = models.SlipFailedFinal
	row.VerifyReason = row.LastError
	s.persistFinal(ctx, row)
	s.pushAck(ctx, accessToken, row.LineUserID,
		"ขอโทษค่ะ ระบบยืนยันสลิปไม่สำเร็จภายในเวลาที่กำหนด 😔\n"+
			"กรุณาส่งสลิปอีกครั้ง หรือติดต่อเจ้าของหอโดยตรงค่ะ")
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
	if err := s.Slips.UpdateAfterAttempt(ctx, row.ID, update); err != nil {
		log.Printf("slip persist-final error id=%s: %v", row.ID.Hex(), err)
	}
}

// expectedReceiver loads the apartment's bill template and builds the
// ReceiverConfig used for matching. Returns hasConfig=false when no
// payment-verification fields are set — caller then SKIPS the receiver
// check (backwards-compat with apartments that haven't onboarded the
// new fields).
func (s *SlipVerifier) expectedReceiver(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) (helpers.ReceiverConfig, bool) {
	tpl, err := s.BillTemplates.GetByApartment(ctx, ownerID, apartmentID)
	if err != nil || tpl == nil {
		return helpers.ReceiverConfig{}, false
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
	return cfg, configured
}

// matchAndMarkPaid finds the unpaid bills whose amounts add up to
// `amount` exactly (with a tiny float tolerance) and marks them paid.
// Search order:
//
//  1. Exact single-bill match (oldest first if duplicates)
//  2. Sum of the K oldest unpaid bills (K=1..N) — handles "tenant paid
//     for multiple back-rent months in one transfer"
//  3. Otherwise no match
//
// Returns the IDs of bills marked paid (empty when no match).
func (s *SlipVerifier) matchAndMarkPaid(
	ctx context.Context,
	ownerID, roomID bson.ObjectID,
	amount float64,
) ([]bson.ObjectID, error) {
	if amount <= 0 {
		return nil, nil
	}
	pending, err := s.Bills.ListByRoom(ctx, ownerID, roomID, "pending", 24)
	if err != nil {
		return nil, err
	}
	if len(pending) == 0 {
		return nil, nil
	}
	// Pending list is sorted newest first by ListByRoom — reverse so
	// we credit oldest first (FIFO is the fair default).
	oldest := make([]models.Bill, len(pending))
	for i, b := range pending {
		oldest[len(pending)-1-i] = b
	}

	const eps = 0.01 // 1-satang tolerance for float compare
	approxEq := func(a, b float64) bool { return math.Abs(a-b) < eps }

	// 1. Single-bill exact match.
	for _, b := range oldest {
		if approxEq(b.GrandTotal, amount) {
			return s.markBillsPaid(ctx, ownerID, []models.Bill{b})
		}
	}
	// 2. Cumulative-sum match (oldest N).
	sum := 0.0
	for i, b := range oldest {
		sum += b.GrandTotal
		if approxEq(sum, amount) {
			return s.markBillsPaid(ctx, ownerID, oldest[:i+1])
		}
		if sum > amount+eps {
			break // overshot — no clean match
		}
	}
	return nil, nil
}

func (s *SlipVerifier) markBillsPaid(
	ctx context.Context,
	ownerID bson.ObjectID,
	bills []models.Bill,
) ([]bson.ObjectID, error) {
	ids := make([]bson.ObjectID, 0, len(bills))
	for _, b := range bills {
		if _, err := s.Bills.UpdateStatus(ctx, ownerID, b.ID, models.BillStatusPaid); err != nil {
			return ids, fmt.Errorf("mark paid bill=%s: %w", b.ID.Hex(), err)
		}
		ids = append(ids, b.ID)
	}
	return ids, nil
}

// buildPaidMessage tailors the "you're paid up" ack to how many bills
// got cleared. One-bill is the common case; multi-bill is the split-pay
// reverse direction (one slip clearing several months at once).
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
