package controllers

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// AdminController serves the platform back-office (/api/admin/*). All routes are
// behind RequireAuth + RequireAdmin, so every handler here can assume the caller
// is an allowlisted platform admin.
type AdminController struct {
	Users       *repositories.UserRepository
	CreditsTx   *repositories.CreditTransactionRepository
	TopupConfig *repositories.TopupConfigRepository
	ServiceCfg  *repositories.ServiceConfigRepository
	EasySlipOn  bool   // whether slip auto-verify is configured (topup availability)
	AdminPhones string // to flag which users are platform admins
}

type adminUserView struct {
	ID       string `json:"id"`
	FullName string `json:"fullName"`
	Phone    string `json:"phone"`
	Role     string `json:"role"`
	// Credits is the total spendable balance (paid + un-expired free);
	// PaidCredits/FreeCredits break it down for the admin.
	Credits             int64      `json:"credits"`
	PaidCredits         int64      `json:"paidCredits"`
	FreeCredits         int64      `json:"freeCredits"`
	FreeCreditsExpireAt *time.Time `json:"freeCreditsExpireAt,omitempty"`
	IsAdmin             bool       `json:"isAdmin"`
	CreatedAt           time.Time  `json:"createdAt"`
}

func (c *AdminController) userView(u *models.User) adminUserView {
	now := time.Now().UTC()
	free := u.EffectiveFreeCredits(now)
	var expireAt *time.Time
	if free > 0 {
		expireAt = u.FreeCreditsExpireAt
	}
	return adminUserView{
		ID:                  u.ID.Hex(),
		FullName:            u.FullName,
		Phone:               u.Phone,
		Role:                u.Role,
		Credits:             u.TotalSpendable(now),
		PaidCredits:         u.Credits,
		FreeCredits:         free,
		FreeCreditsExpireAt: expireAt,
		IsAdmin:             helpers.IsPlatformAdmin(u.Phone, c.AdminPhones),
		CreatedAt:           u.CreatedAt,
	}
}

func startOfMonthUTC(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// Overview — top-line KPIs + a 6-month trend + recent top-ups.
func (c *AdminController) Overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now().UTC()
	monthStart := startOfMonthUTC(now)
	sixMonthsAgo := startOfMonthUTC(now.AddDate(0, -5, 0))

	totalUsers, _ := c.Users.Count(ctx)
	newUsers, _ := c.Users.CountCreatedSince(ctx, monthStart)
	topupCredits, topupBaht, _ := c.CreditsTx.SumSince(ctx, models.CreditTxTypeTopup, monthStart)
	spentCredits, _, _ := c.CreditsTx.SumSince(ctx, models.CreditTxTypeCharge, monthStart)

	buckets, _ := c.CreditsTx.MonthlyBuckets(ctx, sixMonthsAgo)
	series := fillMonths(buckets, now, 6)

	// Recent top-ups with the buyer's display name attached.
	recent, _ := c.CreditsTx.ListRecent(ctx, models.CreditTxTypeTopup, 8)
	recentOut := c.hydrateTx(ctx, recent)

	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"totalUsers":        totalUsers,
		"newUsersThisMonth": newUsers,
		"topupCreditsMonth": topupCredits,
		"revenueBahtMonth":  topupBaht,
		"creditsSpentMonth": -spentCredits, // charges are negative; report positive
		"monthly":           series,
		"recentTopups":      recentOut,
		"topupConfigured":   c.EasySlipOn,
		"generatedAt":       now,
	})
}

type txView struct {
	ID           string    `json:"id"`
	UserID       string    `json:"userId"`
	UserName     string    `json:"userName"`
	UserPhone    string    `json:"userPhone"`
	Type         string    `json:"type"`
	Amount       int64     `json:"amount"`
	BalanceAfter int64     `json:"balanceAfter"`
	Baht         int64     `json:"baht,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

// hydrateTx attaches user name/phone to a batch of transactions in one query.
func (c *AdminController) hydrateTx(ctx context.Context, txs []models.CreditTransaction) []txView {
	ids := make([]bson.ObjectID, 0, len(txs))
	seen := map[bson.ObjectID]bool{}
	for _, t := range txs {
		if !seen[t.UserID] {
			seen[t.UserID] = true
			ids = append(ids, t.UserID)
		}
	}
	byID := map[bson.ObjectID]models.User{}
	if users, err := c.Users.ListByIDs(ctx, ids); err == nil {
		for _, u := range users {
			byID[u.ID] = u
		}
	}
	out := make([]txView, 0, len(txs))
	for _, t := range txs {
		u := byID[t.UserID]
		out = append(out, txView{
			ID: t.ID.Hex(), UserID: t.UserID.Hex(), UserName: u.FullName, UserPhone: u.Phone,
			Type: string(t.Type), Amount: t.Amount, BalanceAfter: t.BalanceAfter, Baht: t.Baht,
			Reason: t.Reason, CreatedAt: t.CreatedAt,
		})
	}
	return out
}

// fillMonths turns the sparse aggregation into a dense `count`-month series
// ending at `now`, so the chart always shows every month even with no activity.
func fillMonths(buckets []repositories.MonthBucket, now time.Time, count int) []repositories.MonthBucket {
	idx := map[[2]int]repositories.MonthBucket{}
	for _, b := range buckets {
		idx[[2]int{b.Year, b.Month}] = b
	}
	out := make([]repositories.MonthBucket, 0, count)
	for i := count - 1; i >= 0; i-- {
		m := startOfMonthUTC(now.AddDate(0, -i, 0))
		key := [2]int{m.Year(), int(m.Month())}
		if b, ok := idx[key]; ok {
			out = append(out, b)
		} else {
			out = append(out, repositories.MonthBucket{Year: key[0], Month: key[1]})
		}
	}
	return out
}

// ListUsers — paged + searchable user directory with balances.
func (c *AdminController) ListUsers(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	// If the admin typed a full phone number (any format), match it against the
	// stored canonical E.164 so "0811112222" finds "+66811112222". Partial queries
	// and names fall through to the substring search unchanged.
	if e164, ok := helpers.NormalizePhone(q); ok {
		q = e164
	}
	page := atoiDefault(r.URL.Query().Get("page"), 1)
	if page < 1 {
		page = 1
	}
	limit := atoiDefault(r.URL.Query().Get("limit"), 25)
	if limit < 1 || limit > 100 {
		limit = 25
	}
	users, total, err := c.Users.List(r.Context(), q, int64((page-1)*limit), int64(limit))
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดรายชื่อผู้ใช้ไม่สำเร็จ", "list_failed")
		return
	}
	views := make([]adminUserView, 0, len(users))
	for i := range users {
		views = append(views, c.userView(&users[i]))
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"users": views, "total": total, "page": page, "limit": limit,
	})
}

// GetUser — a single user + their recent credit ledger.
func (c *AdminController) GetUser(w http.ResponseWriter, r *http.Request) {
	id, err := bson.ObjectIDFromHex(r.PathValue("id"))
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสไม่ถูกต้อง", "invalid_id")
		return
	}
	u, err := c.Users.FindByObjectID(r.Context(), id)
	if err != nil {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบผู้ใช้", "not_found")
		return
	}
	txs, _ := c.CreditsTx.ListByUser(r.Context(), id, 100)
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"user":         c.userView(u),
		"transactions": txs,
	})
}

type adjustCreditsRequest struct {
	Amount int64  `json:"amount"`
	Reason string `json:"reason"`
}

// AdjustCredits — manual grant (amount > 0) or deduction (amount < 0). Records a
// ledger row so every manual change is auditable.
func (c *AdminController) AdjustCredits(w http.ResponseWriter, r *http.Request) {
	id, err := bson.ObjectIDFromHex(r.PathValue("id"))
	if err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รหัสไม่ถูกต้อง", "invalid_id")
		return
	}
	var req adjustCreditsRequest
	if err := helpers.DecodeJSON(r, &req); err != nil || req.Amount == 0 {
		helpers.WriteError(w, http.StatusBadRequest, "กรุณาระบุจำนวนเครดิต", "invalid_amount")
		return
	}
	ctx := r.Context()
	now := time.Now().UTC()
	// A grant lands in the paid wallet; a deduction draws the free wallet first
	// (so it doesn't spuriously fail when the user has un-expired free credits).
	if req.Amount >= 0 {
		_, err = c.Users.AddCredits(ctx, id, req.Amount)
	} else {
		_, err = c.Users.SpendCredits(ctx, id, -req.Amount, now)
	}
	if err == repositories.ErrInsufficientCredit {
		helpers.WriteError(w, http.StatusBadRequest, "เครดิตคงเหลือไม่พอสำหรับการหัก", "insufficient_credit")
		return
	}
	if err == repositories.ErrNotFound {
		helpers.WriteError(w, http.StatusNotFound, "ไม่พบผู้ใช้", "not_found")
		return
	}
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "ปรับเครดิตไม่สำเร็จ", "adjust_failed")
		return
	}
	// Resolve the new total spendable balance for the ledger + response.
	balance := req.Amount
	if u, ferr := c.Users.FindByObjectID(ctx, id); ferr == nil && u != nil {
		balance = u.TotalSpendable(now)
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "ปรับโดยผู้ดูแลระบบ"
	}
	txType := models.CreditTxTypeBonus
	if req.Amount < 0 {
		txType = models.CreditTxTypeCharge
	}
	_ = c.CreditsTx.Record(ctx, &models.CreditTransaction{
		UserID: id, Type: txType, Amount: req.Amount, BalanceAfter: balance, Reason: reason,
	})
	helpers.WriteJSON(w, http.StatusOK, map[string]any{"credits": balance})
}

// GetConfig — current top-up config (bank + packages) and service charge rates.
func (c *AdminController) GetConfig(w http.ResponseWriter, r *http.Request) {
	topup, err := c.TopupConfig.Get(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดตั้งค่าไม่สำเร็จ", "load_failed")
		return
	}
	svc, err := c.ServiceCfg.Get(r.Context())
	if err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "โหลดตั้งค่าไม่สำเร็จ", "load_failed")
		return
	}
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"topup":        topup,
		"service":      svc,
		"slipVerifyOn": c.EasySlipOn,
	})
}

type updateConfigRequest struct {
	Topup struct {
		ReceivingPromptPayID string                `json:"receivingPromptPayId"`
		ReceivingName        string                `json:"receivingName"`
		ReceivingQRDataURL   string                `json:"receivingQrDataUrl"`
		Packages             []models.TopupPackage `json:"packages"`
	} `json:"topup"`
	Service struct {
		BillCharge             int64 `json:"billCharge"`
		LineSendCharge         int64 `json:"lineSendCharge"`
		LineSendVerifiedCharge int64 `json:"lineSendVerifiedCharge"`
		FreeCredits            int64 `json:"freeCredits"`
		FreeCreditsValidDays   int64 `json:"freeCreditsValidDays"`
	} `json:"service"`
}

// UpdateConfig — save bank/packages + charge rates in one shot.
func (c *AdminController) UpdateConfig(w http.ResponseWriter, r *http.Request) {
	var req updateConfigRequest
	if err := helpers.DecodeJSON(r, &req); err != nil {
		helpers.WriteError(w, http.StatusBadRequest, "รูปแบบข้อมูลไม่ถูกต้อง", "invalid_body")
		return
	}
	// Validate + clean packages: positive amount, bonus 0–100, dedup by amount.
	seen := map[int64]bool{}
	pkgs := make([]models.TopupPackage, 0, len(req.Topup.Packages))
	for _, p := range req.Topup.Packages {
		if p.Amount <= 0 || p.BonusPct < 0 || p.BonusPct > 100 || seen[p.Amount] {
			continue
		}
		seen[p.Amount] = true
		pkgs = append(pkgs, p)
	}
	if len(pkgs) == 0 {
		helpers.WriteError(w, http.StatusBadRequest, "ต้องมีอย่างน้อย 1 แพ็กเกจที่ถูกต้อง", "no_packages")
		return
	}
	ctx := r.Context()
	topup := &models.TopupConfig{
		ReceivingPromptPayID: strings.TrimSpace(req.Topup.ReceivingPromptPayID),
		ReceivingName:        strings.TrimSpace(req.Topup.ReceivingName),
		ReceivingQRDataURL:   strings.TrimSpace(req.Topup.ReceivingQRDataURL),
		Packages:             pkgs,
	}
	if err := c.TopupConfig.Update(ctx, topup); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกบัญชี/แพ็กเกจไม่สำเร็จ", "save_failed")
		return
	}
	svc := &models.ServiceConfig{
		BillCharge:             req.Service.BillCharge,
		LineSendCharge:         req.Service.LineSendCharge,
		LineSendVerifiedCharge: req.Service.LineSendVerifiedCharge,
		FreeCredits:            req.Service.FreeCredits,
		FreeCreditsValidDays:   req.Service.FreeCreditsValidDays,
	}
	if err := c.ServiceCfg.Update(ctx, svc); err != nil {
		helpers.WriteError(w, http.StatusInternalServerError, "บันทึกอัตราค่าบริการไม่สำเร็จ", "save_failed")
		return
	}
	c.GetConfig(w, r)
}

func atoiDefault(s string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
		return n
	}
	return def
}
