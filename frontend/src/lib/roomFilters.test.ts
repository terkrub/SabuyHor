/**
 * The rooms page shows a count per view and lets you click a view to see the
 * rows behind it. These tests pin down two things:
 *
 *  1. what each view means — in particular that an ADVANCE booking (a room
 *     still occupied, with the next tenant already booked) counts as booked,
 *     which is not obvious and was previously not the case; and
 *  2. that a card's number always equals the rows clicking it reveals, since
 *     both go through roomMatchesFilter.
 */
import { describe, expect, it } from 'vitest'
import { roomMatchesFilter, type RoomFilter } from './roomFilters'
import type { Room } from './rooms'

function makeRoom(overrides: Partial<Room>): Room {
  return {
    id: 'r',
    ownerId: 'o',
    apartmentId: 'a',
    number: '101',
    tenantName: '',
    tenantPhone: '',
    emergencyName: '',
    emergencyPhone: '',
    moveInAt: null,
    moveOutAt: null,
    keyCards: 0,
    deposit: 0,
    backupCode: '',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

const empty = makeRoom({ number: '101' })
const occupied = makeRoom({ number: '102', tenantName: 'สมชาย' })
/** Empty and waiting for its booked tenant. */
const booked = makeRoom({ number: '103' })
/** Still lived in, with the next tenant already booked — จองล่วงหน้า. */
const occupiedThenBooked = makeRoom({ number: '104', tenantName: 'สมหญิง' })
const leaving = makeRoom({
  number: '105',
  tenantName: 'สมศักดิ์',
  moveOutAt: '2026-10-31T00:00:00Z',
})

/** Rooms 103 and 104 are the ones with a live booking. */
const hasReservation = (r: Room) => r.number === '103' || r.number === '104'
const all = [empty, occupied, booked, occupiedThenBooked, leaving]

const match = (r: Room, f: RoomFilter) => roomMatchesFilter(r, f, hasReservation(r))
const shown = (f: RoomFilter) => all.filter((r) => match(r, f)).map((r) => r.number)

describe('roomMatchesFilter', () => {
  it('counts an advance booking as booked, even though someone still lives there', () => {
    expect(match(occupiedThenBooked, 'reserved')).toBe(true)
    // …and it is still an occupied room. The two views overlap on purpose.
    expect(match(occupiedThenBooked, 'occupied')).toBe(true)
    expect(match(occupiedThenBooked, 'vacant')).toBe(false)
  })

  it('treats a room as vacant only when nobody lives there and nobody has booked it', () => {
    expect(match(empty, 'vacant')).toBe(true)
    expect(match(booked, 'vacant')).toBe(false)
    expect(match(occupied, 'vacant')).toBe(false)
  })

  it('bases occupancy on the tenant, never on the move-out date', () => {
    // A move-out date is a plan, not a departure: the room is still occupied.
    expect(match(leaving, 'occupied')).toBe(true)
    expect(match(leaving, 'movingOut')).toBe(true)
    expect(match(leaving, 'vacant')).toBe(false)
  })

  it('lists only rooms with a move-out date under movingOut', () => {
    expect(shown('movingOut')).toEqual(['105'])
  })

  it('shows every room under all', () => {
    expect(shown('all')).toEqual(['101', '102', '103', '104', '105'])
  })

  it('gives each view exactly the rooms its count promises', () => {
    // The invariant that matters: count === rows revealed, per view.
    expect(shown('occupied')).toEqual(['102', '104', '105'])
    expect(shown('reserved')).toEqual(['103', '104'])
    expect(shown('vacant')).toEqual(['101'])
  })

  it('accounts for every room across the non-overlapping views', () => {
    // occupied + vacant + (booked but empty) covers the building exactly once,
    // which is the sanity check the overlapping counts can no longer provide.
    const occupiedCount = shown('occupied').length
    const vacantCount = shown('vacant').length
    const bookedEmpty = all.filter(
      (r) => match(r, 'reserved') && !match(r, 'occupied'),
    ).length
    expect(occupiedCount + vacantCount + bookedEmpty).toBe(all.length)
  })
})
