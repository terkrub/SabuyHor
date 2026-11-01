package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// ApartmentLineUser is one LINE user that has interacted with an apartment's
// LINE bot. The (apartment_id, line_user_id) pair is unique. RoomID is null
// until the user types a valid link code (or the owner manually links them).
type ApartmentLineUser struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"      json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"  json:"apartmentId"`

	LineUserID  string `bson:"line_user_id" json:"lineUserId"`
	DisplayName string `bson:"display_name" json:"displayName"`
	PictureURL  string `bson:"picture_url"  json:"pictureUrl"`

	// RoomID is set after a successful link. While null the user is "anonymous"
	// — the bot can still talk to them but no per-room data is exposed.
	RoomID   *bson.ObjectID `bson:"room_id,omitempty" json:"roomId,omitempty"`
	LinkedAt *time.Time     `bson:"linked_at,omitempty" json:"linkedAt,omitempty"`

	FollowedAt time.Time `bson:"followed_at"          json:"followedAt"`
	// UnfollowedAt is set by the LINE "unfollow" webhook (the user blocked or
	// removed the OA) and cleared again by FindOrCreate on the next follow or
	// message from them. While set, the UI shows "บล็อกบอท" and every bill /
	// reminder sender skips this user.
	UnfollowedAt      *time.Time `bson:"unfollowed_at,omitempty" json:"unfollowedAt,omitempty"`
	LastInteractionAt time.Time  `bson:"last_interaction_at"  json:"lastInteractionAt"`

	// AIPausedUntil — if set and in the future, the LINE webhook skips the
	// AI handler for this user (so the owner can take over the conversation
	// via the LINE OA Manager app without competing replies). Cleared by
	// auto-expiry, by the owner clicking "ให้ AI ตอบต่อ", or by passing a
	// past time.
	AIPausedUntil *time.Time `bson:"ai_paused_until,omitempty" json:"aiPausedUntil,omitempty"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}
