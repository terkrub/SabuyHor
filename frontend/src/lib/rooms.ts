import { api } from './api'

export type Room = {
  id: string
  ownerId: string
  apartmentId: string
  number: string
  tenantName: string
  tenantPhone: string
  emergencyName: string
  emergencyPhone: string
  moveInAt?: string | null
  moveOutAt?: string | null
  keyCards: number
  deposit: number
  backupCode: string
  roomPrice?: number
  createdAt: string
  updatedAt: string
}

export type RoomNumberBlock = {
  prefix: string
  start: number
  end: number
  padWidth: number
}

export type BulkCreateRoomsInput = {
  blocks?: RoomNumberBlock[]
  numbers?: string[]
}

export type BulkCreateRoomsResult = {
  created: number
  // Backend may return null for empty slices — callers should treat null as [].
  duplicates: string[] | null
  rooms: Room[] | null
}

export type CreateRoomInput = {
  number: string
  tenantName?: string
  tenantPhone?: string
  emergencyName?: string
  emergencyPhone?: string
  moveInAt?: string | null
  moveOutAt?: string | null
  keyCards?: number
  deposit?: number
  backupCode?: string
  roomPrice?: number
}

export type UpdateRoomInput = Partial<CreateRoomInput>

/** Expands a list of generator blocks into concrete numbers — used for the
 *  live preview without hitting the backend. */
export function expandBlocks(blocks: RoomNumberBlock[]): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const b of blocks) {
    if (!Number.isFinite(b.start) || !Number.isFinite(b.end)) continue
    if (b.start > b.end) continue
    for (let i = b.start; i <= b.end; i++) {
      const padded = b.padWidth > 0 ? String(i).padStart(b.padWidth, '0') : String(i)
      const n = `${b.prefix}${padded}`.trim()
      if (!n || seen.has(n)) continue
      seen.add(n)
      out.push(n)
    }
  }
  return out
}

export const rooms = {
  async list(apartmentId: string) {
    const data = await api<{ items: Room[] }>(`/apartments/${apartmentId}/rooms`)
    return data.items ?? []
  },
  bulkCreate(apartmentId: string, input: BulkCreateRoomsInput) {
    return api<BulkCreateRoomsResult>(
      `/apartments/${apartmentId}/rooms/bulk`,
      { method: 'POST', body: JSON.stringify(input) },
    )
  },
  create(apartmentId: string, input: CreateRoomInput) {
    return api<Room>(`/apartments/${apartmentId}/rooms`, {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },
  update(id: string, input: UpdateRoomInput) {
    return api<Room>(`/rooms/${id}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    })
  },
  remove(id: string) {
    return api<void>(`/rooms/${id}`, { method: 'DELETE' })
  },
  /** Deletes EVERY room of the apartment. Founding owner only; the server
   *  requires retyping the apartment's exact name. Bills / finance / meter
   *  history are kept — only rooms and their LINE links go. */
  removeAll(apartmentId: string, confirmName: string) {
    return api<{ deletedRooms: number }>(`/apartments/${apartmentId}/rooms`, {
      method: 'DELETE',
      body: JSON.stringify({ confirm: confirmName }),
    })
  },
}
