package repositories

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
)

// LeaseContractRepository persists issued lease contracts. Contracts are
// immutable after Create except for the narrow status transitions
// (MarkSent, SignIfSent, Cancel) — changing terms means cancel + reissue,
// which keeps the signature evidence honest.
type LeaseContractRepository struct {
	coll *mongo.Collection
	// Assets hydrates the deduped header logo + owner signature on read
	// (see BillRepository.Assets). Wired from main.go; nil keeps inline.
	Assets *BillAssetRepository
}

func NewLeaseContractRepository(db *mongo.Database) *LeaseContractRepository {
	return &LeaseContractRepository{coll: db.Collection("lease_contracts")}
}

func (r *LeaseContractRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			// Contracts page: newest first per apartment.
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "apartment_id", Value: 1},
				{Key: "created_at", Value: -1},
			},
			Options: options.Index().SetName("owner_apartment_recent"),
		},
		{
			// Banner: signed contracts ending soon for one apartment.
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "status", Value: 1},
				{Key: "end_date", Value: 1},
			},
			Options: options.Index().SetName("apartment_status_end"),
		},
		{
			// Reminder worker: signed contracts ending soon, all apartments.
			Keys: bson.D{
				{Key: "status", Value: 1},
				{Key: "end_date", Value: 1},
			},
			Options: options.Index().SetName("status_end"),
		},
	})
	return err
}

// hydrate fills the deduped logo + owner signature back into the header
// snapshot. No-op for inline docs or when Assets is unset. Called by every
// read path (list rows are projected to exclude these fields anyway).
func (r *LeaseContractRepository) hydrate(ctx context.Context, c *models.LeaseContract) {
	hydrateLogo(ctx, r.Assets, c.HeaderSnapshot.LogoAssetID, &c.HeaderSnapshot.LogoDataURL)
	hydrateLogo(ctx, r.Assets, c.HeaderSnapshot.OwnerSignatureAssetID, &c.HeaderSnapshot.OwnerSignatureDataURL)
	// PDF-mode contracts carry the uploaded document deduped in bill_assets
	// (hydrateLogo is asset-store generic — it just resolves a hash to its
	// stored data URL, PDF or image alike).
	hydrateLogo(ctx, r.Assets, c.PDFSnapshot.PdfAssetID, &c.PDFSnapshot.PdfDataURL)
}

func (r *LeaseContractRepository) Create(
	ctx context.Context,
	c *models.LeaseContract,
) (*models.LeaseContract, error) {
	now := time.Now().UTC()
	c.CreatedAt = now
	c.UpdatedAt = now
	res, err := r.coll.InsertOne(ctx, c)
	if err != nil {
		return nil, err
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		c.ID = oid
	}
	return c, nil
}

// listProjection keeps table rows light AND keeps PDPA-sensitive fields
// (tenant id card) plus heavy blobs (signatures, clauses) out of the list
// payload. Full docs come from GetByID.
var leaseListProjection = bson.M{
	"clauses":                                  0,
	"tenant_signature_data_url":                0,
	"tenant_id_card":                           0,
	"header_snapshot.owner_signature_data_url": 0,
	"header_snapshot.logo_data_url":            0,
	// The uploaded PDF (inline on legacy/undeduped docs) is the heaviest
	// blob — never ship it in list rows.
	"pdf_snapshot.pdf_data_url": 0,
	"consent_text":              0,
	"signed_user_agent":         0,
}

func (r *LeaseContractRepository) ListByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	statusFilter string,
) ([]models.LeaseContract, error) {
	filter := bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
	}
	if statusFilter != "" && statusFilter != "all" {
		filter["status"] = statusFilter
	}
	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: -1}}).
		SetProjection(leaseListProjection)
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.LeaseContract, 0)
	for cur.Next(ctx) {
		var c models.LeaseContract
		if err := cur.Decode(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, cur.Err()
}

// CountSignedEndingBetween backs the "สัญญาใกล้หมดอายุ" banner: signed
// contracts whose end_date falls in [fromDay, toDay] (inclusive, both
// "2006-01-02" strings — lexicographic compare works for this format).
func (r *LeaseContractRepository) CountSignedEndingBetween(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	fromDay, toDay string,
) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"status":       models.LeaseSigned,
		"end_date":     bson.M{"$gte": fromDay, "$lte": toDay},
	})
}

func (r *LeaseContractRepository) GetByID(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) (*models.LeaseContract, error) {
	var c models.LeaseContract
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "owner_id": ownerID}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &c)
	return &c, nil
}

// GetByIDUnscoped fetches by _id without owner-scoping so a controller can
// read apartment_id then run the authz chokepoint. Never call from a handler
// without an authz check downstream.
func (r *LeaseContractRepository) GetByIDUnscoped(
	ctx context.Context,
	id bson.ObjectID,
) (*models.LeaseContract, error) {
	var c models.LeaseContract
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &c)
	return &c, nil
}

// GetByIDPublic fetches without the owner-scope check. ONLY for the public
// signing route, which proves authority via the HMAC-signed token.
func (r *LeaseContractRepository) GetByIDPublic(
	ctx context.Context,
	id bson.ObjectID,
) (*models.LeaseContract, error) {
	return r.GetByIDUnscoped(ctx, id)
}

// MarkSent stamps delivery info and flips draft→sent (re-sends keep sent).
// The recipient audit fields record WHO the owner chose to deliver to; an
// empty lineUserID (owner copied the link by hand) keeps any prior recipient
// audit instead of blanking it.
func (r *LeaseContractRepository) MarkSent(
	ctx context.Context,
	id bson.ObjectID,
	lineUserID, displayName string,
) error {
	now := time.Now().UTC()
	set := bson.M{
		"status":     models.LeaseSent,
		"sent_at":    now,
		"updated_at": now,
	}
	if lineUserID != "" {
		set["sent_to_line_user_id"] = lineUserID
		set["sent_to_display_name"] = displayName
	}
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "status": bson.M{"$in": bson.A{
			models.LeaseDraft, models.LeaseSent,
		}}},
		bson.M{"$set": set},
	)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// SignIfSent atomically records the tenant's signature — the $set applies
// ONLY while status is still "sent", so two concurrent sign submissions (or
// a sign racing a cancel) can never both win. Returns ErrNotFound when the
// contract isn't in a signable state; the caller re-fetches to distinguish
// already-signed from cancelled.
func (r *LeaseContractRepository) SignIfSent(
	ctx context.Context,
	id bson.ObjectID,
	signatureDataURL, ip, userAgent, consentText string,
	fieldValues map[string]string,
	at time.Time,
) (*models.LeaseContract, error) {
	set := bson.M{
		"status":                    models.LeaseSigned,
		"signed_at":                 at,
		"tenant_signature_data_url": signatureDataURL,
		"signed_ip":                 ip,
		"signed_user_agent":         userAgent,
		"consent_text":              consentText,
		"updated_at":                at,
	}
	if len(fieldValues) > 0 {
		set["field_values"] = fieldValues
	}
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.LeaseContract
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "status": models.LeaseSent},
		bson.M{"$set": set},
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

// Cancel voids a contract (any non-cancelled state). Signature evidence is
// retained — cancel marks the contract void, it doesn't erase history.
func (r *LeaseContractRepository) Cancel(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	reason string,
) (*models.LeaseContract, error) {
	now := time.Now().UTC()
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.LeaseContract
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{
			"_id":      id,
			"owner_id": ownerID,
			"status":   bson.M{"$ne": models.LeaseCancelled},
		},
		bson.M{"$set": bson.M{
			"status":        models.LeaseCancelled,
			"cancelled_at":  now,
			"cancel_reason": reason,
			"updated_at":    now,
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

// ListSignedEndingBetween is the reminder worker's sweep: signed contracts
// (all apartments) ending within the window. Light projection — the worker
// only needs ids, room, tenant, dates, and the delivery audit fields.
func (r *LeaseContractRepository) ListSignedEndingBetween(
	ctx context.Context,
	fromDay, toDay string,
) ([]models.LeaseContract, error) {
	opts := options.Find().SetProjection(bson.M{
		"owner_id": 1, "apartment_id": 1, "room_id": 1, "room_number": 1,
		"tenant_name": 1, "contract_number": 1, "start_date": 1, "end_date": 1,
		"status": 1, "sent_to_line_user_id": 1,
	})
	cur, err := r.coll.Find(ctx, bson.M{
		"status":   models.LeaseSigned,
		"end_date": bson.M{"$gte": fromDay, "$lte": toDay},
	}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.LeaseContract, 0)
	for cur.Next(ctx) {
		var c models.LeaseContract
		if err := cur.Decode(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, cur.Err()
}

// DeleteByApartment removes every contract for an apartment (cascade on
// apartment delete), owner-scoped.
func (r *LeaseContractRepository) DeleteByApartment(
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
