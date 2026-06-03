import { api } from './api'

/** ApartmentRole mirrors the backend's models.ApartmentRole. Used to
 *  gate owner-only UI (delete, line credentials, member management). */
export type ApartmentRole = 'owner' | 'co_owner' | 'manager'

export type Apartment = {
  id: string
  ownerId: string
  name: string
  address?: string
  description?: string
  totalRooms: number
  availableRooms: number
  monthlyRate: number
  waterRate: number
  electricRate: number
  createdAt: string
  updatedAt: string
  /** Server-stamped role of the requesting user for this apartment.
   *  Frontend uses this — NOT a comparison against ownerId — to decide
   *  what UI to render. Empty/undefined for legacy responses. */
  myRole?: ApartmentRole
}

/** Convenience predicates used across pages — keeps the role checks
 *  in one place so a future role addition (e.g. viewer) only needs
 *  these helpers updated. */
export const apartmentRole = {
  isOwner: (a: Apartment | null | undefined) => a?.myRole === 'owner',
  isOwnerOrCoOwner: (a: Apartment | null | undefined) =>
    a?.myRole === 'owner' || a?.myRole === 'co_owner',
  /** "Can edit LINE channel credentials, apartment metadata, etc." */
  canEditPrivileged: (a: Apartment | null | undefined) =>
    a?.myRole === 'owner' || a?.myRole === 'co_owner',
  /** "Can act on day-to-day operations (rooms, bills, finance, ...)." */
  canOperate: (a: Apartment | null | undefined) =>
    a?.myRole === 'owner' || a?.myRole === 'co_owner' || a?.myRole === 'manager',
  /** Human-readable Thai label for badges/menus. */
  label(role: ApartmentRole | undefined): string {
    switch (role) {
      case 'owner':
        return 'เจ้าของ'
      case 'co_owner':
        return 'เจ้าของร่วม'
      case 'manager':
        return 'ผู้จัดการ'
      default:
        return ''
    }
  },
}

export type CreateApartmentInput = {
  name: string
  address?: string
  description?: string
  totalRooms?: number
  availableRooms?: number
  monthlyRate?: number
  waterRate?: number
  electricRate?: number
}

export type UpdateApartmentInput = Partial<CreateApartmentInput>

export const apartments = {
  async list() {
    const data = await api<{ items: Apartment[] }>('/apartments')
    return data.items ?? []
  },
  get(id: string) {
    return api<Apartment>(`/apartments/${id}`)
  },
  create(input: CreateApartmentInput) {
    return api<Apartment>('/apartments', {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },
  update(id: string, input: UpdateApartmentInput) {
    return api<Apartment>(`/apartments/${id}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    })
  },
  remove(id: string) {
    return api<void>(`/apartments/${id}`, { method: 'DELETE' })
  },
}
