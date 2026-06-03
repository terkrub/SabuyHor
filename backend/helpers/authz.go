package helpers

import (
	"context"
	"errors"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// ─── Errors ─────────────────────────────────────────────────────────────────

// ErrForbidden — the user is authenticated but has no role on the
// requested apartment. Controllers map this to HTTP 403.
var ErrForbidden = errors.New("authz: forbidden")

// ErrApartmentNotFound — the apartment doesn't exist (or the user has
// no access AND we don't want to leak existence). Maps to HTTP 404.
//
// Note: we deliberately return 404 for "no access" so an attacker can't
// enumerate apartment IDs by probing 403 vs 404 responses. Only when
// the user IS a member do we surface real apartment state.
var ErrApartmentNotFound = errors.New("authz: apartment not found")

// ─── Types ──────────────────────────────────────────────────────────────────

// ApartmentLookup is the minimal apartment interface the authz helper
// needs. Avoids a hard dep on the full ApartmentRepository so tests can
// inject a stub.
type ApartmentLookup interface {
	GetByIDUnscoped(ctx context.Context, apartmentID bson.ObjectID) (*models.Apartment, error)
}

// MemberLookup is the minimal apartment-member repo interface.
type MemberLookup interface {
	GetByApartmentAndUser(ctx context.Context, apartmentID, userID bson.ObjectID) (*models.ApartmentMember, error)
}

// ApartmentAuthz is the single authorization chokepoint for every
// protected route that operates on an apartment. ALL controllers go
// through `Authorize` — this is the only place we check who can do
// what to which apartment.
//
// Construct once at startup with the apartment + member repos and
// inject into every controller that handles apartment-scoped routes.
type ApartmentAuthz struct {
	Apartments ApartmentLookup
	Members    MemberLookup
}

func NewApartmentAuthz(apartments ApartmentLookup, members MemberLookup) *ApartmentAuthz {
	return &ApartmentAuthz{Apartments: apartments, Members: members}
}

// AuthDecision is what Authorize returns. Apartment is included so the
// caller doesn't have to re-fetch it; OwnerUserID is the canonical
// principal user of the apartment (used by AI-flow notifications, LINE
// settings lookups, and the legacy created-by stamp).
type AuthDecision struct {
	Apartment   *models.Apartment
	OwnerUserID bson.ObjectID
	// Role is one of RoleOwner / RoleCoOwner / RoleManager.
	Role models.ApartmentRole
	// IsOwner is a shortcut for Role == RoleOwner. The founding creator
	// can do strictly more than any co-owner.
	IsOwner bool
}

// Authorize checks whether `requesterID` has any role on `apartmentID`
// and returns the resolved decision. Resolution order:
//
//  1. requesterID or apartmentID is zero → ErrApartmentNotFound.
//     (Defense in depth — a buggy caller that forgets to gate on JWT
//     auth would otherwise pass the zero ObjectID and match any
//     apartment with a missing owner_id field.)
//  2. Apartment exists? If not → ErrApartmentNotFound.
//  3. Mongo lookup failed with a transport / driver error?
//     → wrapped error (NOT cloaked as 404). The controller maps this
//     to 500 so operators see real failures in logs and metrics.
//  4. requester == apartment.OwnerID → RoleOwner.
//  5. Membership row exists for (apartmentID, requesterID) → that row's Role.
//  6. None of the above → ErrApartmentNotFound (404 cloak so an
//     attacker can't enumerate apartment IDs by probing 403 vs 404).
//
// This is the ONLY place authorization is decided. Repositories no
// longer enforce owner_id in their filters once Phase 2 lands — they
// trust that the caller has already passed through here.
func (a *ApartmentAuthz) Authorize(
	ctx context.Context,
	requesterID, apartmentID bson.ObjectID,
) (*AuthDecision, error) {
	if a == nil || a.Apartments == nil || a.Members == nil {
		return nil, errors.New("authz: not configured")
	}
	// Zero IDs short-circuit to a generic 404. A zero requesterID
	// means the JWT middleware was bypassed (or claims were empty);
	// a zero apartmentID means the path param failed to parse. Both
	// are programming errors, never legitimate access patterns.
	if requesterID.IsZero() || apartmentID.IsZero() {
		return nil, ErrApartmentNotFound
	}
	apt, err := a.Apartments.GetByIDUnscoped(ctx, apartmentID)
	if err != nil {
		// Distinguish "apartment doesn't exist" from "database error".
		// The repo returns repositories.ErrNotFound for the not-found
		// case; anything else is a real failure that operators need
		// to see, not a 404 cloak.
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, ErrApartmentNotFound
		}
		return nil, fmt.Errorf("authz: load apartment: %w", err)
	}
	if apt == nil {
		return nil, ErrApartmentNotFound
	}
	if apt.OwnerID == requesterID {
		return &AuthDecision{
			Apartment:   apt,
			OwnerUserID: apt.OwnerID,
			Role:        models.RoleOwner,
			IsOwner:     true,
		}, nil
	}
	member, err := a.Members.GetByApartmentAndUser(ctx, apartmentID, requesterID)
	if err != nil {
		// Distinguish DB error from "no membership". The repo returns
		// (nil, nil) for the no-membership case — any non-nil err here
		// is a real failure.
		return nil, fmt.Errorf("authz: load membership: %w", err)
	}
	if member == nil {
		return nil, ErrApartmentNotFound // 404 cloak — don't leak existence
	}
	return &AuthDecision{
		Apartment:   apt,
		OwnerUserID: apt.OwnerID,
		Role:        member.Role,
		IsOwner:     false,
	}, nil
}


// ─── Role-based permission gates ────────────────────────────────────────────
//
// Centralised so controllers don't sprinkle role comparisons inline.
// If a new role lands later (e.g. RoleViewer) every gate function gets
// updated in one place.

// CanEditApartmentMeta — edit apartment fields (name, address, rates).
// Owner + CoOwner.
func CanEditApartmentMeta(d *AuthDecision) bool {
	return d != nil && (d.Role == models.RoleOwner || d.Role == models.RoleCoOwner)
}

// CanEditLineCredentials — touch the LINE channel access token /
// channel secret (LineSettings sensitive fields). Owner + CoOwner only.
// Leaking these compromises the apartment's LINE OA, so Managers are
// excluded.
func CanEditLineCredentials(d *AuthDecision) bool {
	return d != nil && (d.Role == models.RoleOwner || d.Role == models.RoleCoOwner)
}

// CanDeleteApartment — the destructive action. Only the founding Owner.
func CanDeleteApartment(d *AuthDecision) bool {
	return d != nil && d.Role == models.RoleOwner
}

// CanManageManagers — add/remove/promote between Manager role. Both
// Owner and CoOwner can.
func CanManageManagers(d *AuthDecision) bool {
	return d != nil && (d.Role == models.RoleOwner || d.Role == models.RoleCoOwner)
}

// CanManageCoOwners — add/remove/promote CoOwner role. Only Owner. This
// protects the founder from being locked out by a rogue co-owner.
func CanManageCoOwners(d *AuthDecision) bool {
	return d != nil && d.Role == models.RoleOwner
}

// CanPerformOperationalAction — everything else (rooms, bills, finance,
// templates, LINE messaging, move-out approvals). All three roles.
func CanPerformOperationalAction(d *AuthDecision) bool {
	return d != nil && (d.Role == models.RoleOwner ||
		d.Role == models.RoleCoOwner ||
		d.Role == models.RoleManager)
}
