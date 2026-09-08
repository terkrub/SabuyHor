import type { Room } from './rooms'

/** The room-list views offered by the rooms page stat cards and filter chips.
 *
 *  Deliberately NOT a partition. A room can be occupied and booked at the same
 *  time (จองล่วงหน้า — someone is still living there with the next tenant
 *  queued behind them), and "moving out" cuts across every other view. Only
 *  `vacant` is defined as an absence.
 */
export type RoomFilter = 'all' | 'vacant' | 'occupied' | 'reserved' | 'movingOut'

/** The single definition of what each view means.
 *
 *  Both the stat-card counts and the rendered list run through this, so a
 *  card's number is always exactly the number of rows clicking it reveals —
 *  they cannot drift apart the way two hand-written predicates would.
 *
 *  `hasReservation` is passed in rather than read off the room because
 *  reservations live in a separate lookup keyed by room id.
 */
export function roomMatchesFilter(
  room: Room,
  filter: RoomFilter,
  hasReservation: boolean,
): boolean {
  switch (filter) {
    case 'all':
      return true
    // Occupancy is the tenant name, everywhere in the app — never a date.
    case 'occupied':
      return room.tenantName.trim() !== ''
    // Any live booking counts, including one queued behind a sitting tenant.
    case 'reserved':
      return hasReservation
    case 'vacant':
      return room.tenantName.trim() === '' && !hasReservation
    // A move-out date is set. Says nothing about whether they have left yet,
    // which is why this overlaps มีผู้เช่า.
    case 'movingOut':
      return !!room.moveOutAt
  }
}
