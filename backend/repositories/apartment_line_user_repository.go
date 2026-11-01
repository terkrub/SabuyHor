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

type ApartmentLineUserRepository struct {
	coll *mongo.Collection
}

func NewApartmentLineUserRepository(db *mongo.Database) *ApartmentLineUserRepository {
	return &ApartmentLineUserRepository{coll: db.Collection("apartment_line_users")}
}

func (r *ApartmentLineUserRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "line_user_id", Value: 1},
			},
			Options: options.Index().SetName("apartment_line_user_unique").SetUnique(true),
		},
		{
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "room_id", Value: 1},
			},
			Options: options.Index().SetName("apartment_room"),
		},
	})
	return err
}

// FindOrCreate ensures an apartment_line_users record exists for the given
// (apartmentId, lineUserId) pair. Used by the webhook on `follow`/`message`
// events. Returns the (possibly newly-created) record.
func (r *ApartmentLineUserRepository) FindOrCreate(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	lineUserID, displayName, pictureURL string,
) (*models.ApartmentLineUser, error) {
	now := time.Now().UTC()
	opts := options.FindOneAndUpdate().
		SetUpsert(true).
		SetReturnDocument(options.After)

	set := bson.M{
		"owner_id":            ownerID,
		"apartment_id":        apartmentID,
		"line_user_id":        lineUserID,
		"last_interaction_at": now,
		"updated_at":          now,
	}
	if displayName != "" {
		set["display_name"] = displayName
	}
	if pictureURL != "" {
		set["picture_url"] = pictureURL
	}

	var u models.ApartmentLineUser
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"apartment_id": apartmentID, "line_user_id": lineUserID},
		bson.M{
			"$set": set,
			"$setOnInsert": bson.M{
				"created_at":  now,
				"followed_at": now,
			},
			// Any event that reaches this code — a follow, or a message — can
			// only come from someone who currently has the OA added, so it
			// proves an earlier unfollow/block is over. Without this the
			// "บล็อกบอท" flag was permanent: a tenant who blocked the bot and
			// re-added it minutes later stayed flagged forever, and the bill
			// sender (which skips unfollowed users) refused to send to them.
			"$unset": bson.M{"unfollowed_at": ""},
		},
		opts,
	).Decode(&u)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// Get returns the user record for (apartmentID, lineUserID). Returns
// ErrNotFound if the user has never followed the bot.
func (r *ApartmentLineUserRepository) Get(
	ctx context.Context,
	apartmentID bson.ObjectID,
	lineUserID string,
) (*models.ApartmentLineUser, error) {
	var u models.ApartmentLineUser
	err := r.coll.FindOne(ctx, bson.M{
		"apartment_id": apartmentID,
		"line_user_id": lineUserID,
	}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *ApartmentLineUserRepository) MarkUnfollowed(
	ctx context.Context,
	apartmentID bson.ObjectID,
	lineUserID string,
) error {
	now := time.Now().UTC()
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"apartment_id": apartmentID, "line_user_id": lineUserID},
		bson.M{"$set": bson.M{
			"unfollowed_at": now,
			"updated_at":    now,
		}},
	)
	return err
}

// LinkRoom binds an existing user record to a room. Returns ErrNotFound if
// the user doesn't exist for that apartment.
func (r *ApartmentLineUserRepository) LinkRoom(
	ctx context.Context,
	apartmentID bson.ObjectID,
	lineUserID string,
	roomID bson.ObjectID,
) (*models.ApartmentLineUser, error) {
	now := time.Now().UTC()
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var u models.ApartmentLineUser
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"apartment_id": apartmentID, "line_user_id": lineUserID},
		bson.M{"$set": bson.M{
			"room_id":    roomID,
			"linked_at":  now,
			"updated_at": now,
		}},
		opts,
	).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// SetAIPause marks the user as "owner is handling — AI silent" until the
// given time. Idempotent; safe to call repeatedly to extend the pause.
func (r *ApartmentLineUserRepository) SetAIPause(
	ctx context.Context,
	apartmentID bson.ObjectID,
	lineUserID string,
	until time.Time,
) (*models.ApartmentLineUser, error) {
	now := time.Now().UTC()
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var u models.ApartmentLineUser
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"apartment_id": apartmentID, "line_user_id": lineUserID},
		bson.M{"$set": bson.M{
			"ai_paused_until": until.UTC(),
			"updated_at":      now,
		}},
		opts,
	).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// SetAIPauseByID — owner-side variant scoped by (ownerID, mongo _id).
// Same effect as SetAIPause but uses the user's _id, matching the
// pattern used by the existing /line-users/{id} endpoints.
func (r *ApartmentLineUserRepository) SetAIPauseByID(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	until time.Time,
) (*models.ApartmentLineUser, error) {
	now := time.Now().UTC()
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var u models.ApartmentLineUser
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		bson.M{"$set": bson.M{
			"ai_paused_until": until.UTC(),
			"updated_at":      now,
		}},
		opts,
	).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// ClearAIPauseByID — owner-side variant.
func (r *ApartmentLineUserRepository) ClearAIPauseByID(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) (*models.ApartmentLineUser, error) {
	now := time.Now().UTC()
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var u models.ApartmentLineUser
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		bson.M{
			"$unset": bson.M{"ai_paused_until": ""},
			"$set":   bson.M{"updated_at": now},
		},
		opts,
	).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// ClearAIPause removes the pause so the AI starts replying again. Used by
// the "ให้ AI ตอบต่อ" button.
func (r *ApartmentLineUserRepository) ClearAIPause(
	ctx context.Context,
	apartmentID bson.ObjectID,
	lineUserID string,
) (*models.ApartmentLineUser, error) {
	now := time.Now().UTC()
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var u models.ApartmentLineUser
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"apartment_id": apartmentID, "line_user_id": lineUserID},
		bson.M{
			"$unset": bson.M{"ai_paused_until": ""},
			"$set":   bson.M{"updated_at": now},
		},
		opts,
	).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// UnlinkRoom clears room_id and linked_at while keeping the LINE user record
// (so the bot can still talk to them).
func (r *ApartmentLineUserRepository) UnlinkRoom(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) error {
	now := time.Now().UTC()
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		bson.M{
			"$set":   bson.M{"updated_at": now},
			"$unset": bson.M{"room_id": "", "linked_at": ""},
		},
	)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// UnlinkAllByRoom clears room_id on every LINE user record currently
// tied to this room. Returns the number of records affected (usually
// 0 or 1, but historical duplicates are handled gracefully).
//
// Called by the tenant-turnover sweep in RoomController.Update when
// the owner changes the tenant_name — old tenants must lose chat
// access to their former room immediately.
func (r *ApartmentLineUserRepository) UnlinkAllByRoom(
	ctx context.Context,
	ownerID, roomID bson.ObjectID,
) (int64, error) {
	now := time.Now().UTC()
	res, err := r.coll.UpdateMany(ctx,
		bson.M{"owner_id": ownerID, "room_id": roomID},
		bson.M{
			"$set":   bson.M{"updated_at": now},
			"$unset": bson.M{"room_id": "", "linked_at": ""},
		},
	)
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

// GetActiveByRoom returns ONE linked LINE user for a room — the most
// recently updated binding, so a tenant who re-linked from a new account
// resolves to the account they use now, deterministically (FindOne without
// a sort returned an ARBITRARY row when a room carried several bindings).
// "Active" = roomId set + not unfollowed. Returns (nil, nil) when no link.
// Callers that deliver bills should use ListActiveByRoom (send-to-all).
func (r *ApartmentLineUserRepository) GetActiveByRoom(
	ctx context.Context,
	ownerID, apartmentID, roomID bson.ObjectID,
) (*models.ApartmentLineUser, error) {
	var u models.ApartmentLineUser
	err := r.coll.FindOne(ctx, bson.M{
		"owner_id":      ownerID,
		"apartment_id":  apartmentID,
		"room_id":       roomID,
		"unfollowed_at": bson.M{"$exists": false},
	}, options.FindOne().SetSort(bson.D{{Key: "updated_at", Value: -1}})).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// ListActiveByRoom returns EVERY LINE account currently linked to a room,
// newest binding first. A room can legitimately carry several (a couple
// sharing the room, or a tenant who re-linked from a new account while the
// old row stayed) — bill sends and reminders go to ALL of them (owner's
// call), so nobody misses a bill because an arbitrary FindOne picked a
// stale account.
func (r *ApartmentLineUserRepository) ListActiveByRoom(
	ctx context.Context,
	ownerID, apartmentID, roomID bson.ObjectID,
) ([]models.ApartmentLineUser, error) {
	cur, err := r.coll.Find(ctx, bson.M{
		"owner_id":      ownerID,
		"apartment_id":  apartmentID,
		"room_id":       roomID,
		"unfollowed_at": bson.M{"$exists": false},
	}, options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	var users []models.ApartmentLineUser
	if err := cur.All(ctx, &users); err != nil {
		return nil, err
	}
	return users, nil
}

// ListByApartment returns every LINE user for an apartment, newest interactions first.
func (r *ApartmentLineUserRepository) ListByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) ([]models.ApartmentLineUser, error) {
	opts := options.Find().SetSort(bson.D{{Key: "last_interaction_at", Value: -1}})
	cur, err := r.coll.Find(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
	}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	out := make([]models.ApartmentLineUser, 0)
	for cur.Next(ctx) {
		var u models.ApartmentLineUser
		if err := cur.Decode(&u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, cur.Err()
}

// ListLinkedByApartment returns only LINE users that are linked to a room
// (used for the broadcast feature so we don't message random anonymous users).
func (r *ApartmentLineUserRepository) ListLinkedByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) ([]models.ApartmentLineUser, error) {
	cur, err := r.coll.Find(ctx, bson.M{
		"owner_id":      ownerID,
		"apartment_id":  apartmentID,
		"room_id":       bson.M{"$exists": true},
		"unfollowed_at": bson.M{"$exists": false},
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	out := make([]models.ApartmentLineUser, 0)
	for cur.Next(ctx) {
		var u models.ApartmentLineUser
		if err := cur.Decode(&u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, cur.Err()
}

func (r *ApartmentLineUserRepository) DeleteByApartment(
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
