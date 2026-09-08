/**
 * Regression test for the cross-room data leak.
 *
 * RoomsPage keeps ONE RoomEditModal mounted for the whole page, so a single
 * antd form store is shared by every room edited in a session. While the modal
 * destroyed its content on close, that store kept the PREVIOUS room's values
 * and won the merge against the next room's initialValues — so opening room B
 * showed, and saving room B wrote, room A's tenant data. Owners walking
 * room-to-room adding emergency contacts corrupted a whole corridor this way.
 *
 * These tests drive the component exactly as RoomsPage does — one mounted
 * instance, opened and closed by prop, with the room swapped between opens —
 * and assert both on what the user sees and on what is actually sent to the
 * API. The second test is the one that matters: it fails if the wrong room's
 * data would be persisted.
 */
import { App as AntApp } from 'antd'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Room } from '../lib/rooms'
import { RoomEditModal } from './RoomEditModal'

const update = vi.fn()
const create = vi.fn()

vi.mock('../lib/rooms', () => ({
  rooms: {
    update: (...args: unknown[]) => update(...args),
    create: (...args: unknown[]) => create(...args),
  },
}))

function makeRoom(overrides: Partial<Room>): Room {
  return {
    id: 'room-id',
    ownerId: 'owner',
    apartmentId: 'apt-1',
    number: '000',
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

/** Fully populated — every field is a chance for something to leak. */
const roomA = makeRoom({
  id: 'A',
  number: '101',
  tenantName: 'สมชาย ผู้เช่าเอ',
  tenantPhone: '0810000001',
  emergencyName: 'ญาติของเอ',
  emergencyPhone: '0820000001',
  keyCards: 2,
  deposit: 5000,
  backupCode: 'AAA111',
})

/** Deliberately sparse: its blanks must overwrite A's values, not inherit them. */
const roomB = makeRoom({
  id: 'B',
  number: '102',
  tenantName: 'สมหญิง ผู้เช่าบี',
  tenantPhone: '0810000002',
})

/** Mirrors RoomsPage: a single always-mounted modal whose `open`, `room` and
 *  `mode` are all derived from one piece of state that is nulled on close. */
function Harness({ room }: { room: Room | null }) {
  return (
    <AntApp>
      <RoomEditModal
        open={room !== null}
        apartmentId="apt-1"
        room={room}
        mode={room ? 'edit' : 'create'}
        onClose={() => {}}
        onSaved={() => {}}
      />
    </AntApp>
  )
}

const field = (label: string) => screen.getByLabelText(label) as HTMLInputElement

describe('RoomEditModal — data must never cross between rooms', () => {
  beforeEach(() => {
    update.mockReset()
    create.mockReset()
  })

  it('shows the room being opened, not the one edited before it', async () => {
    const { rerender } = render(<Harness room={roomA} />)
    await waitFor(() => expect(field('ชื่อผู้เช่า').value).toBe(roomA.tenantName))

    // Close, then open a different room — the corridor-walking flow.
    rerender(<Harness room={null} />)
    rerender(<Harness room={roomB} />)

    await waitFor(() => expect(field('ชื่อผู้เช่า').value).toBe(roomB.tenantName))
    expect(field('เบอร์ติดต่อ').value).toBe(roomB.tenantPhone)
    // B has no emergency contact: A's must not show through.
    expect(field('ชื่อผู้ติดต่อฉุกเฉิน').value).toBe('')
    expect(field('เบอร์ติดต่อฉุกเฉิน').value).toBe('')
    expect(field('รหัสสำรอง').value).toBe('')
  })

  it('saves the opened room with its own data', async () => {
    update.mockResolvedValue(roomB)
    const { rerender } = render(<Harness room={roomA} />)
    await waitFor(() => expect(field('ชื่อผู้เช่า').value).toBe(roomA.tenantName))

    rerender(<Harness room={null} />)
    rerender(<Harness room={roomB} />)
    await waitFor(() => expect(field('ชื่อผู้เช่า').value).toBe(roomB.tenantName))

    await userEvent.click(screen.getByRole('button', { name: 'บันทึก' }))
    await waitFor(() => expect(update).toHaveBeenCalledTimes(1))

    const [id, payload] = update.mock.calls[0] as [string, Record<string, unknown>]
    expect(id).toBe(roomB.id)
    expect(payload.tenantName).toBe(roomB.tenantName)
    expect(payload.tenantPhone).toBe(roomB.tenantPhone)
    // The fields A had filled and B does not — the actual corruption.
    expect(payload.emergencyName).toBe('')
    expect(payload.emergencyPhone).toBe('')
    expect(payload.backupCode).toBe('')
    expect(payload.deposit).toBe(0)
    expect(payload.keyCards).toBe(0)
  })

  it('opens the create form blank after a room has been edited', async () => {
    const { rerender } = render(<Harness room={roomA} />)
    await waitFor(() => expect(field('ชื่อผู้เช่า').value).toBe(roomA.tenantName))

    rerender(<Harness room={null} />)
    // Same shape as clicking เพิ่มห้องใหม่: open with no room.
    render(<Harness room={null} />)

    rerender(
      <AntApp>
        <RoomEditModal
          open
          apartmentId="apt-1"
          room={null}
          mode="create"
          onClose={() => {}}
          onSaved={() => {}}
        />
      </AntApp>,
    )

    await waitFor(() => expect(field('หมายเลขห้อง').value).toBe(''))
    expect(field('ชื่อผู้เช่า').value).toBe('')
    expect(field('ชื่อผู้ติดต่อฉุกเฉิน').value).toBe('')
  })
})
