package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// ApartmentRole defines what a user can do inside one apartment.
//
// The hierarchy is total: Owner > CoOwner > Manager. There is exactly
// ONE Owner per apartment — the founding creator — and they're stored
// on apartments.owner_id, NOT in this collection. CoOwner and Manager
// rows live here. See AuthorizeApartment for how the chokepoint
// resolves a user's role for a given apartment.
type ApartmentRole string

const (
	// RoleOwner is the founder/principal of an apartment. There is at
	// most one Owner per apartment and they cannot be removed by anyone
	// else. Owner is derived from apartments.owner_id; no row in this
	// collection ever has Role=Owner.
	RoleOwner ApartmentRole = "owner"

	// RoleCoOwner ("เจ้าของร่วม") has full operational access including
	// LINE channel credentials and apartment metadata edits. They can
	// add/remove Managers but NOT other CoOwners (only Owner can).
	// They cannot delete the apartment.
	RoleCoOwner ApartmentRole = "co_owner"

	// RoleManager ("ผู้จัดการ") has full operational access (rooms,
	// bills, finance, templates, LINE messaging) but cannot edit LINE
	// credentials, apartment metadata, or manage members.
	RoleManager ApartmentRole = "manager"
)

// IsKnownRole reports whether `r` is one of the roles stored in this
// collection (CoOwner or Manager). Owner is NOT a known stored role.
func IsKnownStoredRole(r ApartmentRole) bool {
	return r == RoleCoOwner || r == RoleManager
}

// ApartmentMember binds one User to one Apartment with an explicit
// role. Membership rows are the source of truth for non-owner access.
//
// Privacy: the User's email is intentionally NOT denormalized here. The
// repository joins to users only when the caller is allowed to see
// email (owner + co-owners get to see emails to manage invites; other
// members see only display name).
type ApartmentMember struct {
	ID          bson.ObjectID `bson:"_id,omitempty"   json:"id"`
	ApartmentID bson.ObjectID `bson:"apartment_id"    json:"apartmentId"`
	UserID      bson.ObjectID `bson:"user_id"         json:"userId"`
	Role        ApartmentRole `bson:"role"            json:"role"`
	// InvitedBy is the user who added this member. Useful for the audit
	// trail; the UI shows "added by <name>".
	InvitedBy bson.ObjectID `bson:"invited_by"      json:"invitedBy"`
	CreatedAt time.Time     `bson:"created_at"      json:"createdAt"`
	UpdatedAt time.Time     `bson:"updated_at"      json:"updatedAt"`
}

// AddMemberRequest is the body for POST /apartments/{id}/members.
type AddMemberRequest struct {
	// Phone of an existing SabaiHor user (any accepted format; normalized to
	// E.164 for lookup). If no user matches, the request fails — v1 only adds
	// accounts that already exist.
	Phone string        `json:"phone"`
	Role  ApartmentRole `json:"role"`
}

// UpdateMemberRoleRequest is the body for PATCH /apartments/{id}/members/{memberId}.
type UpdateMemberRoleRequest struct {
	Role ApartmentRole `json:"role"`
}

// ApartmentMemberView is the API response shape for listing members.
// Includes the synthesised owner row at the top so the UI can render
// "Owner: คุณ A · Co-owner: คุณ B · Manager: คุณ C" in one pass.
//
// IsOwner is true ONLY for the synthesised owner entry — owners are
// not stored in apartment_members. ID is empty for that synthetic row
// so the UI knows not to render a remove button on it.
type ApartmentMemberView struct {
	ID       bson.ObjectID `json:"id,omitempty"`
	UserID   bson.ObjectID `json:"userId"`
	FullName string        `json:"fullName"`
	// Phone is omitted from the JSON when the viewer doesn't have
	// permission to see it (anyone below CoOwner).
	Phone     string        `json:"phone,omitempty"`
	Role      ApartmentRole `json:"role"`
	IsOwner   bool          `json:"isOwner"`
	InvitedBy bson.ObjectID `json:"invitedBy,omitempty"`
	CreatedAt time.Time     `json:"createdAt"`
}
