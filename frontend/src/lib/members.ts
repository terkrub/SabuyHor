// Apartment members API client — wraps the backend endpoints that
// manage who has access to an apartment beyond the founding Owner.
//
// Role model (mirrors backend models.ApartmentRole):
//   - "owner"     — founder, exactly one per apartment, stored on
//                    apartments.owner_id (synthesised in the list)
//   - "co_owner"  — เจ้าของร่วม, full access except cannot delete the
//                    apartment, cannot manage other CoOwners
//   - "manager"   — ผู้จัดการ, operational access only; cannot edit
//                    LINE credentials, apartment metadata, or members

import { api } from './api'
import type { ApartmentRole } from './apartments'

/** One row in the members list. The owner row is synthesised by the
 *  backend from apartments.owner_id and is identified by isOwner=true
 *  (the id field for that row will be all zeros — don't render delete
 *  controls on it). */
export type ApartmentMemberView = {
  /** All-zero ObjectID for the synthesised owner row; real ObjectID
   *  otherwise. */
  id: string
  userId: string
  fullName: string
  /** Empty when the viewer doesn't have permission to see phone numbers
   *  (i.e. they are a Manager looking at peers). E.164. */
  phone?: string
  role: ApartmentRole
  isOwner: boolean
  invitedBy?: string
  createdAt: string
}

export type AddMemberInput = {
  /** Must match an existing SabaiHor user account — backend looks up
   *  by phone number (any accepted format). */
  phone: string
  /** "co_owner" or "manager". The backend rejects "owner" (the founder
   *  is implicit via apartments.owner_id and cannot be assigned). */
  role: Exclude<ApartmentRole, 'owner'>
}

export type UpdateMemberRoleInput = {
  role: Exclude<ApartmentRole, 'owner'>
}

export const membersApi = {
  /** List Owner + every Co-owner / Manager for an apartment. The owner
   *  row is always first. Returns the viewer's effective role too so
   *  the UI doesn't have to read it from the apartment object again. */
  async list(apartmentId: string): Promise<{
    members: ApartmentMemberView[]
    myRole: ApartmentRole
  }> {
    return api<{ members: ApartmentMemberView[]; myRole: ApartmentRole }>(
      `/apartments/${apartmentId}/members`,
    )
  },

  /** Invite an existing SabaiHor user by phone. Returns the new
   *  member row. Backend errors map to:
   *    - 404 user_not_found    → phone doesn't match any account
   *    - 400 already_owner     → phone belongs to the apartment's founder
   *    - 409 already_member    → user already has a role here
   *    - 403 forbidden_role    → requester can't add this role
   *      (e.g. a CoOwner trying to add another CoOwner)
   */
  async add(apartmentId: string, input: AddMemberInput): Promise<{
    member: ApartmentMemberView
  }> {
    return api<{ member: ApartmentMemberView }>(
      `/apartments/${apartmentId}/members`,
      { method: 'POST', body: JSON.stringify(input) },
    )
  },

  /** Promote / demote between Manager and CoOwner. Self-demotion is
   *  always allowed; self-promotion is blocked server-side. */
  async updateRole(
    apartmentId: string,
    memberId: string,
    input: UpdateMemberRoleInput,
  ): Promise<{ member: ApartmentMemberView }> {
    return api<{ member: ApartmentMemberView }>(
      `/apartments/${apartmentId}/members/${memberId}`,
      { method: 'PATCH', body: JSON.stringify(input) },
    )
  },

  /** Remove a member. Self-removal ("leave apartment") is always
   *  allowed regardless of role. Otherwise gated by canMutateRole. */
  async remove(apartmentId: string, memberId: string): Promise<void> {
    await api<{ ok: true }>(
      `/apartments/${apartmentId}/members/${memberId}`,
      { method: 'DELETE' },
    )
  },
}
