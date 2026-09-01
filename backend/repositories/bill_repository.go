package repositories

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
	"sabuyhor/backend/textutil"
)

type BillRepository struct {
	coll *mongo.Collection
	// Assets, when set, hydrates the deduped logo into each bill's snapshot on
	// read. Wired from main.go after construction; nil keeps legacy behaviour
	// (inline logos only) so tests work without it.
	Assets *BillAssetRepository
}

func NewBillRepository(db *mongo.Database) *BillRepository {
	return &BillRepository{coll: db.Collection("bills")}
}

// EnsureIndexes creates indexes for common access patterns.
func (r *BillRepository) EnsureIndexes(ctx context.Context) error {
	// Backfill `active` on bills predating the field so the unique partial
	// index below covers existing data too (active = status != void).
	// Idempotent: after the first run the filter matches nothing. Runs before
	// the index so the index sees the backfilled values. Safe & additive —
	// nothing reads `active` except the index.
	_, _ = r.coll.UpdateMany(ctx,
		bson.M{"active": bson.M{"$exists": false}},
		mongo.Pipeline{{{Key: "$set", Value: bson.M{
			"active": bson.M{"$ne": bson.A{"$status", string(models.BillStatusVoid)}},
		}}}},
	)

	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "apartment_id", Value: 1},
				{Key: "year", Value: -1},
				{Key: "month", Value: -1},
			},
			Options: options.Index().SetName("owner_apt_period"),
		},
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "room_id", Value: 1},
				{Key: "year", Value: -1},
				{Key: "month", Value: -1},
			},
			Options: options.Index().SetName("owner_room_period"),
		},
		// Uniqueness backstop: at most one LIVE (non-void) bill per
		// (owner, room, year, month). Partial filter on `active: true` so
		// voided bills leave the key space and a re-create is allowed.
		// MongoDB partial filters don't support $ne/$in, which is exactly why
		// we derive the boolean `active` instead of filtering on status.
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "room_id", Value: 1},
				{Key: "year", Value: 1},
				{Key: "month", Value: 1},
			},
			Options: options.Index().
				SetName("uniq_owner_room_period_active").
				SetUnique(true).
				SetPartialFilterExpression(bson.M{"active": true}),
		},
	})
	return err
}

func (r *BillRepository) Create(ctx context.Context, b *models.Bill) error {
	now := time.Now().UTC()
	b.CreatedAt = now
	b.UpdatedAt = now
	// A live bill occupies its room-month slot; only void frees it.
	b.Active = b.Status != models.BillStatusVoid
	res, err := r.coll.InsertOne(ctx, b)
	if err != nil {
		return err
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		b.ID = oid
	}
	return nil
}

// hydrate fills the deduped logo into a bill's snapshot. No-op for old inline
// bills (LogoDataURL already set) or when Assets is unset. Called by every read
// path so all consumers see a fully-populated snapshot.
func (r *BillRepository) hydrate(ctx context.Context, b *models.Bill) {
	hydrateLogo(ctx, r.Assets, b.TemplateSnapshot.LogoAssetID, &b.TemplateSnapshot.LogoDataURL)
}

func (r *BillRepository) GetByID(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) (*models.Bill, error) {
	var b models.Bill
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "owner_id": ownerID}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &b)
	return &b, nil
}

// GetByIDUnscoped fetches a bill by _id without owner-scoping. Used by
// controllers that operate on /bills/{id} (no apartmentID in the path):
// they need to read the bill first to discover its apartment_id, then
// run the authz chokepoint against that. Never call directly from a
// handler without an authz check downstream.
func (r *BillRepository) GetByIDUnscoped(
	ctx context.Context,
	id bson.ObjectID,
) (*models.Bill, error) {
	var b models.Bill
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &b)
	return &b, nil
}

// GetByIDPublic fetches a bill without the owner-scope check. ONLY use this
// when the caller has otherwise proven authority — the public bill-share
// route guards access via an HMAC-signed token tied to this bill ID.
func (r *BillRepository) GetByIDPublic(
	ctx context.Context,
	id bson.ObjectID,
) (*models.Bill, error) {
	var b models.Bill
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &b)
	return &b, nil
}

// ListByApartment returns bills for an apartment, optionally filtered by
// year and month.
func (r *BillRepository) ListByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	year, month int,
) ([]models.Bill, error) {
	filter := bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
	}
	if year > 0 {
		filter["year"] = year
	}
	if month >= 1 && month <= 12 {
		filter["month"] = month
	}
	// Fetch in a stable order, then fix the room order in Go below — Mongo can
	// only sort room_number strings lexically, which puts A10 before A2.
	opts := options.Find().SetSort(bson.D{
		{Key: "year", Value: -1},
		{Key: "month", Value: -1},
		{Key: "room_number", Value: 1},
	})
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.Bill, 0)
	for cur.Next(ctx) {
		var b models.Bill
		if err := cur.Decode(&b); err != nil {
			return nil, err
		}
		r.hydrate(ctx, &b)
		out = append(out, b)
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	// Newest period first, rooms in natural order within it (A2 before A10) —
	// same fix as room_repository.List, since Mongo has no natural collation.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Year != out[j].Year {
			return out[i].Year > out[j].Year
		}
		if out[i].Month != out[j].Month {
			return out[i].Month > out[j].Month
		}
		return textutil.NaturalLess(out[i].RoomNumber, out[j].RoomNumber)
	})
	return out, nil
}

// ListByRoom returns the most recent bills for a single room, optionally
// filtered by status. Used by the LINE AI assistant when a tenant asks
// "ดูบิลของฉัน". `limit` capped at 24 to keep the AI prompt small.
func (r *BillRepository) ListByRoom(
	ctx context.Context,
	ownerID, roomID bson.ObjectID,
	statusFilter string,
	limit int,
) ([]models.Bill, error) {
	if limit <= 0 || limit > 24 {
		limit = 6
	}
	filter := bson.M{
		"owner_id": ownerID,
		"room_id":  roomID,
	}
	switch statusFilter {
	case "pending":
		filter["status"] = models.BillStatusPending
	case "paid":
		filter["status"] = models.BillStatusPaid
	default:
		// "all" or unknown — exclude void since they're not actionable.
		filter["status"] = bson.M{"$ne": models.BillStatusVoid}
	}
	opts := options.Find().
		SetSort(bson.D{{Key: "year", Value: -1}, {Key: "month", Value: -1}}).
		SetLimit(int64(limit))
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.Bill, 0)
	for cur.Next(ctx) {
		var b models.Bill
		if err := cur.Decode(&b); err != nil {
			return nil, err
		}
		r.hydrate(ctx, &b)
		out = append(out, b)
	}
	return out, cur.Err()
}

// LastRentByRoom returns, per room, the rent unit price charged on the most
// recent non-void bill (any status — a pending bill's rent is still the last
// agreed price). Feeds the create-bill grid's rent prefill: last bill →
// room special price → apartment default. One aggregation for the whole
// apartment instead of a per-room query from the browser.
func (r *BillRepository) LastRentByRoom(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) (map[bson.ObjectID]float64, error) {
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: bson.M{
			"owner_id":     ownerID,
			"apartment_id": apartmentID,
			"status":       bson.M{"$ne": models.BillStatusVoid},
		}}},
		{{Key: "$sort", Value: bson.D{{Key: "year", Value: -1}, {Key: "month", Value: -1}, {Key: "created_at", Value: -1}}}},
		{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: "$room_id"},
			{Key: "lines", Value: bson.D{{Key: "$first", Value: "$lines"}}},
		}}},
	}
	cur, err := r.coll.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := map[bson.ObjectID]float64{}
	for cur.Next(ctx) {
		var row struct {
			RoomID bson.ObjectID              `bson:"_id"`
			Lines  []models.GeneratedBillLine `bson:"lines"`
		}
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		if ln := RentLine(row.Lines); ln != nil {
			out[row.RoomID] = ln.UnitPrice
		}
	}
	return out, cur.Err()
}

// RentLine picks the RENT line of a bill — never a metered line (water /
// electric) and never a total. Exact item id "rent" first; else the first
// non-metered line whose label reads as rent (a recreated template item
// carries a random id but still says ค่าเช่า / ค่าห้อง / rent). Nil when the
// bill has no rent line at all.
func RentLine(lines []models.GeneratedBillLine) *models.GeneratedBillLine {
	for i := range lines {
		if lines[i].ItemID == "rent" && !lines[i].HasMeter {
			return &lines[i]
		}
	}
	for i := range lines {
		ln := &lines[i]
		if ln.HasMeter {
			continue
		}
		label := strings.ToLower(ln.Label)
		if strings.Contains(ln.Label, "ค่าเช่า") || strings.Contains(ln.Label, "ค่าห้อง") || strings.Contains(label, "rent") {
			return ln
		}
	}
	return nil
}

// GetByRoomAndMonth finds an existing non-void bill for the same room in the
// same period. Returns nil (not ErrNotFound) when nothing matches so the caller
// can distinguish "no bill yet" from a real error.
func (r *BillRepository) GetByRoomAndMonth(
	ctx context.Context,
	ownerID, roomID bson.ObjectID,
	year, month int,
) (*models.Bill, error) {
	filter := bson.M{
		"owner_id": ownerID,
		"room_id":  roomID,
		"year":     year,
		"month":    month,
		"status":   bson.M{"$ne": models.BillStatusVoid},
	}
	var b models.Bill
	err := r.coll.FindOne(ctx, filter).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil // no existing bill — not an error
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &b)
	return &b, nil
}

// BillUpdateContent carries the fields that get replaced when an
// owner regenerates a bill for the same (room, month, year). Status,
// finance_entry_id, owner_id, room_id, year, month, and created_at are
// preserved so the bill keeps its identity (LINE share links, finance
// entry linkage) — only the calculated contents are refreshed.
type BillUpdateContent struct {
	BillDate         string
	BillNumber       string
	TenantName       string
	Lines            []models.GeneratedBillLine
	GrandTotal       float64
	TemplateSnapshot models.BillTemplateSnapshot
	// DueDate + penalty terms get refreshed on regenerate so a policy
	// change at the apartment level propagates to in-flight pending
	// bills. The controller decides whether to override an
	// admin-edited DueDate or keep it.
	DueDate        string
	PenaltyPerDay  float64
	PenaltyEnabled bool
}

// UpdateContent replaces the calculated parts of a bill in place.
// Used by the "regenerate" path so we never have two bills for the
// same (room, month, year) — the existing one gets refreshed instead.
// Returns ErrNotFound if the bill doesn't exist for this owner.
func (r *BillRepository) UpdateContent(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	c BillUpdateContent,
) (*models.Bill, error) {
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.Bill
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		bson.M{"$set": bson.M{
			"bill_date":         c.BillDate,
			"bill_number":       c.BillNumber,
			"tenant_name":       c.TenantName,
			"lines":             c.Lines,
			"grand_total":       c.GrandTotal,
			"template_snapshot": c.TemplateSnapshot,
			"due_date":          c.DueDate,
			"penalty_per_day":   c.PenaltyPerDay,
			"penalty_enabled":   c.PenaltyEnabled,
			// Regenerate only ever targets a pending (live) bill — keep the
			// slot occupied and backfill `active` on legacy rows.
			"active":     true,
			"updated_at": time.Now().UTC(),
		}},
		opts,
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &updated)
	return &updated, nil
}

// UpdateStatus sets the bill's status and updated_at timestamp.
func (r *BillRepository) UpdateStatus(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	status models.BillStatus,
) (*models.Bill, error) {
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.Bill
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		bson.M{"$set": bson.M{
			"status": status,
			// Keep the slot flag in lockstep with status: voiding frees the
			// (room, year, month) slot for a re-create; pending/paid hold it.
			"active":     status != models.BillStatusVoid,
			"updated_at": time.Now().UTC(),
		}},
		opts,
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &updated)
	return &updated, nil
}

// BillPayment is the input to ApplyPayment — describes how a single
// slip credit modifies a bill. Built by the slip verifier's per-bill
// matcher.
type BillPayment struct {
	// AmountToCredit is added to paid_amount via $inc (atomic).
	AmountToCredit float64
	// LockExpectedTotal, when non-zero, sets expected_total IF
	// currently zero. Passing 0 means "do not change."
	LockExpectedTotal float64
	// MarkPaid flips status to "paid" when the caller has already
	// decided this credit fully covers the bill. Caller's math —
	// repo just applies the requested mutation.
	MarkPaid bool
	// PenaltyWaived sets the flag the UI displays. True only when
	// the caller chose the "forgiving" match path.
	PenaltyWaived bool
}

// ApplyPayment credits an amount to a bill atomically and (optionally)
// flips status. Returns the updated document. The $inc on paid_amount
// is what makes concurrent slips arriving for the same bill safe —
// two simultaneous calls land on different document versions instead
// of clobbering each other.
//
// IMPORTANT: this is the ONLY way bills get paid_amount updated.
// Don't poke paid_amount via UpdateOwned or you lose the atomic $inc.
func (r *BillRepository) ApplyPayment(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	p BillPayment,
) (*models.Bill, error) {
	now := time.Now().UTC()
	set := bson.M{"updated_at": now}
	if p.MarkPaid {
		set["status"] = models.BillStatusPaid
	}
	if p.PenaltyWaived {
		set["penalty_waived"] = true
	}

	update := bson.M{"$set": set}
	if p.AmountToCredit > 0 {
		update["$inc"] = bson.M{"paid_amount": p.AmountToCredit}
	}
	// $min protects the locked target: first write wins, later writes
	// can't lower it. expected_total stays whatever was set first.
	if p.LockExpectedTotal > 0 {
		update["$min"] = bson.M{"expected_total": p.LockExpectedTotal}
		// $min only works if the field exists. Use a separate $setOnInsert-style
		// pattern: if currently 0/missing, set to the new value via an extra
		// upsert clause. Mongo lacks "$setIfZero", so do it in two stages with
		// a conditional update is overkill — instead just rely on $max from 0:
		// $max(field, x) sets field to x when field < x (including missing → 0).
		delete(update, "$min")
		update["$max"] = bson.M{"expected_total": p.LockExpectedTotal}
	}

	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.Bill
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		update,
		opts,
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &updated)
	return &updated, nil
}

// WaivePenalty drops the late-fee for a specific bill by locking
// expected_total at grandTotal. Returns the updated bill plus a
// `closed` flag that's true when the waiver brought paid_amount up
// to (or past) the new expected_total — caller is expected to also
// flip status and sync the finance entry in that case.
//
// Idempotent: calling on an already-waived bill is a no-op (the $max
// on expected_total can't lower it below grandTotal once set).
//
// Why not also flip status here? Because the finance entry sync is
// the controller's job and we want a single place that decides
// "this bill is paid now." The repo just adjusts the numbers.
func (r *BillRepository) WaivePenalty(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) (bill *models.Bill, closed bool, err error) {
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.Bill
	// $min ensures we LOWER expected_total to grandTotal if it was
	// previously locked higher (i.e. tenant had partially paid and
	// expected was locked to grandTotal+penalty). For bills that
	// have never been locked, $min vs 0 would store 0 — guard with
	// a conditional update via a two-stage upsert is overkill; the
	// trick is to also send a $max from grandTotal in the same op,
	// which forces expected_total to AT LEAST grandTotal.
	//
	// Net effect: expected_total becomes exactly grandTotal,
	// regardless of prior state.
	err = r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		[]bson.M{
			// Aggregation-pipeline update: set expected_total to
			// grandTotal unconditionally. This is the cleanest way
			// to "reset" a locked field without juggling $min/$max.
			{"$set": bson.M{
				"expected_total": "$grand_total",
				"penalty_waived": true,
				"updated_at":     time.Now().UTC(),
			}},
		},
		opts,
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, false, ErrNotFound
	}
	if err != nil {
		return nil, false, err
	}
	r.hydrate(ctx, &updated)
	closed = updated.PaidAmount+0.01 >= updated.GrandTotal
	return &updated, closed, nil
}

// UpdateDueDate overrides the due date on a single bill. Used by the
// admin "ปรับวันครบกำหนด" action after the bill has already been
// created. Penalty terms (per_day / enabled) are NOT touched here —
// only the date. Returns ErrNotFound if the bill doesn't exist for
// this owner.
func (r *BillRepository) UpdateDueDate(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	dueDate string,
) (*models.Bill, error) {
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.Bill
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		bson.M{"$set": bson.M{
			"due_date":   dueDate,
			"updated_at": time.Now().UTC(),
		}},
		opts,
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &updated)
	return &updated, nil
}

// SetFinanceEntryID links a bill to its corresponding finance entry after
// the entry has been created.
func (r *BillRepository) SetFinanceEntryID(
	ctx context.Context,
	billID, financeEntryID bson.ObjectID,
) error {
	_, err := r.coll.UpdateByID(ctx, billID, bson.M{
		"$set": bson.M{
			"finance_entry_id": financeEntryID,
			"updated_at":       time.Now().UTC(),
		},
	})
	return err
}

// DeleteByApartment removes every bill for an apartment. Called by the
// apartment cascade-delete path. Owner-scoped for defense-in-depth even
// though apartment_id alone is enough.
func (r *BillRepository) DeleteByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
	})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}
