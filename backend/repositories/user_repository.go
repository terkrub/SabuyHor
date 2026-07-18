package repositories

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
)

var (
	ErrNotFound           = errors.New("not found")
	ErrInsufficientCredit = errors.New("insufficient credit")
	ErrDuplicate          = errors.New("duplicate")
)

type UserRepository struct {
	coll *mongo.Collection
}

func NewUserRepository(db *mongo.Database) *UserRepository {
	return &UserRepository{coll: db.Collection("users")}
}

func (r *UserRepository) EnsureIndexes(ctx context.Context) error {
	// Identity moved from email to phone. Drop the old unique-email index if it
	// still exists (ignore "not found"), then create a PARTIAL unique index on
	// phone. Partial (only docs where phone is a string) is essential: any legacy
	// email-only rows have no `phone` field, and a plain unique index would treat
	// them all as null → duplicate-key → startup failure. It also lets new
	// phone-registered users coexist with legacy rows during the transition.
	_ = r.coll.Indexes().DropOne(ctx, "uniq_email")
	_, err := r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "phone", Value: 1}},
		Options: options.Index().SetUnique(true).SetName("uniq_phone").
			SetPartialFilterExpression(bson.M{"phone": bson.M{"$type": "string"}}),
	})
	return err
}

// UpdatePassword sets a new password hash (used by the OTP password-reset flow).
func (r *UserRepository) UpdatePassword(ctx context.Context, id bson.ObjectID, passwordHash string) error {
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id},
		bson.M{"$set": bson.M{"password_hash": passwordHash, "updated_at": time.Now().UTC()}},
	)
	return err
}

func (r *UserRepository) FindByPhone(ctx context.Context, phone string) (*models.User, error) {
	var u models.User
	err := r.coll.FindOne(ctx, bson.M{"phone": phone}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepository) FindByID(ctx context.Context, id string) (*models.User, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, ErrNotFound
	}
	return r.FindByObjectID(ctx, oid)
}

func (r *UserRepository) FindByObjectID(ctx context.Context, id bson.ObjectID) (*models.User, error) {
	var u models.User
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// ListByIDs hydrates a batch of users by their IDs. Used by the member
// list endpoint to attach display name / email to membership rows in a
// single query. Order is not preserved — caller indexes by ID. Missing
// IDs are silently omitted (deleted users).
func (r *UserRepository) ListByIDs(ctx context.Context, ids []bson.ObjectID) ([]models.User, error) {
	if len(ids) == 0 {
		return []models.User{}, nil
	}
	cur, err := r.coll.Find(ctx, bson.M{"_id": bson.M{"$in": ids}})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	out := make([]models.User, 0, len(ids))
	for cur.Next(ctx) {
		var u models.User
		if err := cur.Decode(&u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, cur.Err()
}

// Count returns the total number of users (platform-wide). Admin dashboard.
func (r *UserRepository) Count(ctx context.Context) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{})
}

// CountCreatedSince counts users registered at or after `since`. Admin dashboard
// ("new users this month").
func (r *UserRepository) CountCreatedSince(ctx context.Context, since time.Time) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{"created_at": bson.M{"$gte": since}})
}

// List returns a page of users (newest first), optionally filtered by a
// case-insensitive substring match on name or phone, plus the total match
// count. Admin users screen.
func (r *UserRepository) List(ctx context.Context, q string, skip, limit int64) ([]models.User, int64, error) {
	filter := bson.M{}
	if q = strings.TrimSpace(q); q != "" {
		rx := bson.M{"$regex": regexp.QuoteMeta(q), "$options": "i"}
		filter["$or"] = []bson.M{{"full_name": rx}, {"phone": rx}}
	}
	total, err := r.coll.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: -1}}).
		SetSkip(skip).
		SetLimit(limit)
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = cur.Close(ctx) }()
	out := make([]models.User, 0)
	for cur.Next(ctx) {
		var u models.User
		if err := cur.Decode(&u); err != nil {
			return nil, 0, err
		}
		out = append(out, u)
	}
	return out, total, cur.Err()
}

func (r *UserRepository) Create(ctx context.Context, u *models.User) error {
	now := time.Now().UTC()
	u.CreatedAt = now
	u.UpdatedAt = now
	if u.Role == "" {
		u.Role = "owner"
	}
	res, err := r.coll.InsertOne(ctx, u)
	if err != nil {
		return err
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		u.ID = oid
	}
	return nil
}

// AddCredits atomically increments credits and returns the new balance.
// amount can be negative to deduct; returns ErrInsufficientCredit when the
// balance would go below zero.
func (r *UserRepository) AddCredits(ctx context.Context, userID bson.ObjectID, amount int64) (int64, error) {
	now := time.Now().UTC()
	filter := bson.M{"_id": userID}
	if amount < 0 {
		filter["credits"] = bson.M{"$gte": -amount}
	}
	update := bson.M{
		"$inc": bson.M{"credits": amount},
		"$set": bson.M{"updated_at": now},
	}
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)

	var updated models.User
	err := r.coll.FindOneAndUpdate(ctx, filter, update, opts).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		if amount < 0 {
			// Distinguish: user missing vs insufficient funds.
			if _, findErr := r.FindByObjectID(ctx, userID); findErr == nil {
				return 0, ErrInsufficientCredit
			}
		}
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	return updated.Credits, nil
}

// SpendResult breaks a spend across the two wallets and reports the resulting
// total spendable balance (what the ledger records as BalanceAfter).
type SpendResult struct {
	FreeSpent  int64 // drawn from the (un-expired) free wallet
	PaidSpent  int64 // drawn from the paid wallet
	TotalAfter int64 // total spendable balance after the spend
	// FreeExpireAt is the expiry that was on the free wallet at spend time. A
	// refund uses it to decide whether restoring FreeSpent is still valid — an
	// already-expired free credit must not be resurrected. nil = the free wallet
	// never expires (restore freely).
	FreeExpireAt *time.Time
}

// SpendCredits deducts `cost` from the user, drawing the UN-EXPIRED free wallet
// first and the paid wallet for any remainder — all in one atomic update guarded
// on total-spendable >= cost. An already-expired free wallet is treated as 0 and
// zeroed out as a side effect (its stale expiry is cleared once the wallet hits
// 0). Returns the free/paid split and the new total; ErrInsufficientCredit when
// the balance is too low, ErrNotFound when the user is missing.
//
// The guard + arithmetic run server-side via an aggregation-pipeline update so
// two concurrent spends can never over-draw (no read-modify-write window). Legacy
// docs that predate the free fields are handled with $ifNull.
func (r *UserRepository) SpendCredits(ctx context.Context, userID bson.ObjectID, cost int64, now time.Time) (SpendResult, error) {
	if cost <= 0 {
		u, err := r.FindByObjectID(ctx, userID)
		if err != nil {
			return SpendResult{}, err
		}
		return SpendResult{TotalAfter: u.TotalSpendable(now)}, nil
	}

	paid := bson.M{"$ifNull": bson.A{"$credits", int64(0)}}
	rawFree := bson.M{"$ifNull": bson.A{"$free_credits", int64(0)}}
	// A free wallet is expired (counts as 0) when its expiry (if any) is at/before now.
	expired := bson.M{"$and": bson.A{
		bson.M{"$ne": bson.A{"$free_credits_expire_at", nil}},
		bson.M{"$lte": bson.A{"$free_credits_expire_at", now}},
	}}
	effFree := bson.M{"$cond": bson.A{expired, int64(0), rawFree}}
	freeSpend := bson.M{"$min": bson.A{effFree, cost}}

	filter := bson.M{
		"_id":   userID,
		"$expr": bson.M{"$gte": bson.A{bson.M{"$add": bson.A{paid, effFree}}, cost}},
	}
	pipeline := bson.A{
		bson.M{"$set": bson.M{
			// rawFree - freeSpend: subtract from the STORED balance, not effFree. An
			// expired wallet has effFree=0 so freeSpend=0, leaving rawFree untouched —
			// a spend never silently wipes expired credits. The expiry sweep is the
			// SOLE owner of removing them (and it writes the "expire" ledger row), so
			// no lapsed credit ever disappears without an audit trail.
			"free_credits": bson.M{"$subtract": bson.A{rawFree, freeSpend}},
			// paid - (cost - freeSpend): the remainder after the free wallet.
			"credits":    bson.M{"$subtract": bson.A{paid, bson.M{"$subtract": bson.A{cost, freeSpend}}}},
			"updated_at": now,
		}},
		bson.M{"$set": bson.M{
			// Drop a now-stale expiry only when the free wallet is genuinely empty
			// (a normal spend that drains it) — NOT when it's merely expired-and-
			// intact, so the sweep can still find and account for it.
			"free_credits_expire_at": bson.M{"$cond": bson.A{
				bson.M{"$lte": bson.A{"$free_credits", int64(0)}}, nil, "$free_credits_expire_at",
			}},
		}},
	}

	opts := options.FindOneAndUpdate().SetReturnDocument(options.Before)
	var before models.User
	err := r.coll.FindOneAndUpdate(ctx, filter, pipeline, opts).Decode(&before)
	if errors.Is(err, mongo.ErrNoDocuments) {
		// No match = either the user is gone or the guard failed (too poor).
		if _, findErr := r.FindByObjectID(ctx, userID); findErr == nil {
			return SpendResult{}, ErrInsufficientCredit
		}
		return SpendResult{}, ErrNotFound
	}
	if err != nil {
		return SpendResult{}, err
	}

	// Recompute the split from the atomic pre-image (the exact doc the pipeline
	// transformed), so the ledger records where the credits came from.
	beforeEffFree := before.EffectiveFreeCredits(now)
	freeSpent := beforeEffFree
	if freeSpent > cost {
		freeSpent = cost
	}
	return SpendResult{
		FreeSpent:    freeSpent,
		PaidSpent:    cost - freeSpent,
		TotalAfter:   before.Credits + beforeEffFree - cost,
		FreeExpireAt: before.FreeCreditsExpireAt,
	}, nil
}

// RefundSpend restores a previously-spent amount to its ORIGINAL wallets: the
// paid portion always goes back to the paid wallet; the free portion goes back to
// the free wallet with its original expiry — but ONLY if that expiry hasn't
// passed. An already-expired free credit is gone for good and is NOT resurrected
// (freeExpireAt <= now → the free portion is dropped). Used to unwind a charge
// when a later step fails; all amounts are non-negative.
func (r *UserRepository) RefundSpend(ctx context.Context, userID bson.ObjectID, freeAmount, paidAmount int64, freeExpireAt *time.Time, now time.Time) error {
	inc := bson.M{}
	set := bson.M{"updated_at": now}
	if paidAmount > 0 {
		inc["credits"] = paidAmount
	}
	// Restore the free portion only while it would still be valid (nil = never
	// expires → always restore). Re-stamp the original expiry in case the spend
	// emptied the wallet and cleared it.
	if freeAmount > 0 && (freeExpireAt == nil || now.Before(*freeExpireAt)) {
		inc["free_credits"] = freeAmount
		set["free_credits_expire_at"] = freeExpireAt
	}
	update := bson.M{"$set": set}
	if len(inc) > 0 {
		update["$inc"] = inc
	}
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": userID}, update)
	return err
}

// ExpiredFreeCredit describes one free wallet the expiry sweep zeroed out.
type ExpiredFreeCredit struct {
	UserID       bson.ObjectID
	Amount       int64 // free credits that expired (positive)
	BalanceAfter int64 // total spendable after (= the paid wallet, since free→0)
}

// ExpireFreeCredits proactively zeroes every free wallet whose expiry has passed,
// returning what was cleared so the caller can write "expired" ledger rows. Each
// wallet is cleared with an atomic FindOneAndUpdate (ReturnDocument Before), so a
// concurrent spend can't be lost. Processes at most `limit` wallets per call
// (<=0 means no cap) to bound a single sweep tick.
func (r *UserRepository) ExpireFreeCredits(ctx context.Context, now time.Time, limit int) ([]ExpiredFreeCredit, error) {
	var out []ExpiredFreeCredit
	// $lte on a date operand uses type bracketing, so null/missing expiries are
	// excluded (a never-expiring wallet is never swept); $ne makes that explicit.
	filter := bson.M{
		"free_credits":           bson.M{"$gt": int64(0)},
		"free_credits_expire_at": bson.M{"$ne": nil, "$lte": now},
	}
	update := bson.M{"$set": bson.M{
		"free_credits":           int64(0),
		"free_credits_expire_at": nil,
		"updated_at":             now,
	}}
	opts := options.FindOneAndUpdate().SetReturnDocument(options.Before)
	for {
		var before models.User
		err := r.coll.FindOneAndUpdate(ctx, filter, update, opts).Decode(&before)
		if errors.Is(err, mongo.ErrNoDocuments) {
			break // none left to expire
		}
		if err != nil {
			return out, err
		}
		out = append(out, ExpiredFreeCredit{
			UserID:       before.ID,
			Amount:       before.FreeCredits,
			BalanceAfter: before.Credits, // free wallet is now 0
		})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func IsDuplicateKey(err error) bool {
	var we mongo.WriteException
	if errors.As(err, &we) {
		for _, e := range we.WriteErrors {
			if e.Code == 11000 {
				return true
			}
		}
	}
	return mongo.IsDuplicateKeyError(err)
}
