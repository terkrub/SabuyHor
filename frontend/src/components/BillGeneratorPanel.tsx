/**
 * BillGeneratorPanel — batch or single-room bill generation.
 *
 * Shows ALL rooms in a table with meter-reading inputs (water before/after,
 * electric before/after). The user can fill everything at once, then generate
 * bills for selected rooms. Draft data is persisted in localStorage so it
 * survives page navigation.
 */

import {
  CheckCircleOutlined,
  DeleteOutlined,
  ExperimentOutlined,
  EyeOutlined,
  HomeOutlined,
  PlusOutlined,
  PrinterOutlined,
  SaveOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons'
import {
  Alert,
  App as AntApp,
  Button,
  Card,
  Checkbox,
  Col,
  Input,
  InputNumber,
  Popover,
  Row,
  Select,
  Skeleton,
  Space,
  Tag,
  Typography,
  Modal,
} from 'antd'
import dayjs from 'dayjs'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useApartmentCtx } from '../lib/layoutCtx'
import { rooms as roomsApi, type Room } from '../lib/rooms'
import {
  billsApi,
  computeLineTotal,
  type BillTemplate,
  type GeneratedBill,
  type CreateBillRequest,
  type MeterReading,
  type ItemOverride,
} from '../lib/billTemplate'
import { BillPrintView } from './BillPrintView'
import { useServiceRates } from '../lib/serviceRates'

const { Text } = Typography

const THAI_MONTHS = [
  'มกราคม', 'กุมภาพันธ์', 'มีนาคม', 'เมษายน',
  'พฤษภาคม', 'มิถุนายน', 'กรกฎาคม', 'สิงหาคม',
  'กันยายน', 'ตุลาคม', 'พฤศจิกายน', 'ธันวาคม',
]

const thb = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

// ─── Draft persistence ──────────────────────────────────────────────────────

const DRAFT_PREFIX = 'sabaihor.billDraft.'

type CustomFee = {
  id: string
  label: string
  amount: number
}

type RoomMeterDraft = {
  waterBefore: number
  waterAfter: number
  electricBefore: number
  electricAfter: number
  roomPrice?: number
  /** One-off custom lines for this room this period (negative = discount). */
  customFees?: CustomFee[]
}

type DraftState = {
  month: number
  year: number
  timestamp: number
  rooms: Record<string, RoomMeterDraft>
}

function draftKey(apartmentId: string) {
  return `${DRAFT_PREFIX}${apartmentId}`
}

const DRAFT_EXPIRY_MS = 7 * 24 * 60 * 60 * 1000 // 7 days

function loadDraft(apartmentId: string): DraftState | null {
  try {
    const raw = localStorage.getItem(draftKey(apartmentId))
    if (!raw) return null
    const draft = JSON.parse(raw) as DraftState
    // Expire old drafts (e.g., from last month) so they start fresh
    if (!draft.timestamp || Date.now() - draft.timestamp > DRAFT_EXPIRY_MS) {
      clearDraft(apartmentId)
      return null
    }
    return draft
  } catch {
    return null
  }
}

function saveDraft(apartmentId: string, draft: DraftState) {
  try {
    localStorage.setItem(draftKey(apartmentId), JSON.stringify(draft))
  } catch { /* quota exceeded — non-fatal */ }
}

function clearDraft(apartmentId: string) {
  try {
    localStorage.removeItem(draftKey(apartmentId))
  } catch { /* non-fatal */ }
}

// ─── Component ──────────────────────────────────────────────────────────────

type Props = {
  apartmentId: string
  tpl: BillTemplate | null
  onGenerated: (bills: GeneratedBill[]) => void
  /** 'all' = the batch grid (default). 'single' = one room laid out as the
   *  invoice being filled in. BOTH views run on the same state, drafts and
   *  generate path — a value typed in one is what the other shows. */
  mode?: 'all' | 'single'
}

export function BillGeneratorPanel({ apartmentId, tpl, onGenerated, mode = 'all' }: Props) {
  const { message, modal } = AntApp.useApp()
  const rates = useServiceRates()
  // Bills are charged to the apartment OWNER's wallet (whoever acts), so we
  // gate + display on the owner's balance — not the signed-in user's own
  // credits. After a charge, refreshBalance() re-fetches the apartment (owner
  // balance) + profile so the header pill and this gate stay in sync.
  const { apartment, ownerCredits, reloadApartment, reloadUser } = useApartmentCtx()
  const isOwner = apartment?.myRole === 'owner'
  const credits = ownerCredits
  const outOfCredits = credits <= 0
  const refreshBalance = () => {
    reloadApartment()
    reloadUser()
  }

  const [roomList, setRoomList] = useState<Room[] | null>(null)
  const [month, setMonth] = useState<number>(dayjs().month() + 1)
  const [year, setYear] = useState<number>(dayjs().year())
  const [meterData, setMeterData] = useState<Record<string, RoomMeterDraft>>({})
  // Rooms the owner has TOUCHED this session. The load-time autofill (which
  // trickles in over the network) must never overwrite a row the owner is
  // already typing into — that silent clobber was why bills didn't match the
  // screen unless values were saved first.
  const dirtyRooms = useRef<Set<string>>(new Set())
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [lastSelectedIdx, setLastSelectedIdx] = useState<number | null>(null)
  const [generating, setGenerating] = useState<string | null>(null) // roomId being generated
  const [savingMeters, setSavingMeters] = useState(false)
  const [generatedRooms, setGeneratedRooms] = useState<Set<string>>(new Set())
  const [previewBill, setPreviewBill] = useState<GeneratedBill | null>(null)
  // Single-room view: which room the owner is filling in. Persisted per
  // apartment so switching tabs and coming back lands on the same room.
  const [singleRoomId, setSingleRoomId] = useState<string | null>(() => {
    try {
      return sessionStorage.getItem(`sabaihor.singlebill.${apartmentId}`)
    } catch {
      return null
    }
  })
  useEffect(() => {
    try {
      if (singleRoomId) sessionStorage.setItem(`sabaihor.singlebill.${apartmentId}`, singleRoomId)
    } catch {
      /* private mode */
    }
  }, [singleRoomId, apartmentId])
  // Room ids that already have a (non-void) bill for the selected period →
  // those regenerate for FREE, so they don't count toward the credit cost.
  // Keyed-load so a stale period's result is ignored.
  const [billedState, setBilledState] = useState<{ key: string; ids: Set<string> }>({
    key: '',
    ids: new Set(),
  })
  // Rent charged on each room's most recent bill — the FIRST source in the
  // owner's rent chain (last bill → room special price → apartment default
  // → template price). Reloaded after every generate so the next room /
  // next month sees what was just billed.
  const [lastRent, setLastRent] = useState<Record<string, number>>({})
  const loadLastRent = useCallback(() => {
    if (!apartmentId) return
    billsApi
      .getLastRent(apartmentId)
      .then(setLastRent)
      .catch(() => {})
  }, [apartmentId])
  useEffect(() => {
    loadLastRent()
  }, [loadLastRent])

  /** Effective rent for a room: what the owner typed this session, else the
   *  last bill's rent, else the room's special price, else the apartment
   *  default, else the template price. Every rent read in this panel — the
   *  input value, the live total, and the bill request — goes through here. */
  function effectiveRent(room: Room, m: RoomMeterDraft | undefined): number {
    if (m?.roomPrice !== undefined && m.roomPrice >= 0) return m.roomPrice
    const last = lastRent[room.id]
    if (last !== undefined && last >= 0) return last
    if (room.roomPrice != null && room.roomPrice >= 0) return room.roomPrice
    if (apartment?.monthlyRate != null && apartment.monthlyRate > 0) return apartment.monthlyRate
    return rentItem?.unitPrice ?? 0
  }

  // Load rooms
  // Classify a stored meter-reading row against the TEMPLATE's actual item
  // ids first (custom items get random ids like "k3j9x2a" but a label such
  // as "ค่าน้ำ"), falling back to the conventional 'water'/'electric' ids.
  // Matching by substring alone dropped external-API rows written under
  // custom template ids — the grid showed 0/0 despite correct data.
  const tplRef = useRef(tpl)
  tplRef.current = tpl
  function classifyMeterItem(itemId: string): 'water' | 'electric' | null {
    const items = tplRef.current?.items
    const w = items?.find((i) => i.hasMeter && (i.id === 'water' || i.label.includes('น้ำ') || i.label.includes('ประปา')))
    const e = items?.find((i) => i.hasMeter && (i.id === 'electric' || i.label.includes('ไฟ')))
    if (w && itemId === w.id) return 'water'
    if (e && itemId === e.id) return 'electric'
    if (itemId === 'water' || itemId.includes('water')) return 'water'
    if (itemId === 'electric' || itemId.includes('electric')) return 'electric'
    return null
  }

  // Pull the SERVER half of the draft (rent override + custom fees per room)
  // for a period and merge it in: any room the owner has already touched on
  // THIS device keeps its local values (typing always wins); every other room
  // takes what was saved from another device. Meter fields are untouched —
  // they come from the meter_readings prefill.
  const mergeServerDrafts = useCallback(
    async (y: number, m: number) => {
      try {
        const rows = await billsApi.listDrafts(apartmentId, y, m)
        if (rows.length === 0) return
        setMeterData((prev) => {
          const next = { ...prev }
          for (const d of rows) {
            if (dirtyRooms.current.has(d.roomId)) continue
            const cur = next[d.roomId] ?? { waterBefore: 0, waterAfter: 0, electricBefore: 0, electricAfter: 0 }
            next[d.roomId] = {
              ...cur,
              roomPrice: d.rentOverride ?? cur.roomPrice,
              customFees:
                d.customFees.length > 0
                  ? d.customFees.map((f) => ({ id: crypto.randomUUID(), label: f.label, amount: f.amount }))
                  : cur.customFees,
            }
          }
          return next
        })
      } catch {
        /* best-effort — the localStorage draft still applies */
      }
    },
    [apartmentId],
  )

  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    roomsApi
      .list(apartmentId)
      .then(async (list) => {
        if (!alive) return
        // Hide rooms with no tenant — only occupied rooms get monthly bills.
        // Vacant + reserved rooms (where tenantName is still empty until the
        // move-in bill flips them to occupied) are skipped here.
        const sorted = list
          .filter((r) => r.tenantName.trim() !== '')
          .sort((a, b) => a.number.localeCompare(b.number, 'th', { numeric: true }))
        setRoomList(sorted)

        // Restore draft
        const draft = loadDraft(apartmentId)
        if (draft) {
          setMonth(draft.month)
          setYear(draft.year)
          setMeterData(draft.rooms)
        }

        // Select ALL rooms by default
        setSelected(new Set(sorted.map((r) => r.id)))

        // Auto-fill meter readings from previous month for all rooms — in
        // PARALLEL (the old sequential loop took seconds on a 50-room
        // building, a window where typed values could be clobbered by
        // late-arriving responses).
        const currentMonth = draft?.month ?? dayjs().month() + 1
        const currentYear = draft?.year ?? dayjs().year()
        // Cross-device: rent overrides + fees saved from another browser.
        void mergeServerDrafts(currentYear, currentMonth)
        await Promise.all(sorted.map(async (room) => {
          if (!alive) return
          try {
            const readings = await billsApi.getMeterReadings(apartmentId, room.id, currentYear, currentMonth)
            if (!alive) return
            if (readings.length > 0) {
              const patch: Partial<RoomMeterDraft> = {}
              for (const rd of readings) {
                const kind = classifyMeterItem(rd.itemId)
                if (kind === 'water') {
                  patch.waterBefore = rd.before
                  if (rd.after !== undefined) patch.waterAfter = rd.after
                } else if (kind === 'electric') {
                  patch.electricBefore = rd.before
                  if (rd.after !== undefined) patch.electricAfter = rd.after
                }
              }
              // Only set if we don't already have draft data for this room
              // AND the owner hasn't touched the row while this request was
              // in flight — typed values always beat the autofill.
              if (!draft?.rooms?.[room.id] && !dirtyRooms.current.has(room.id)) {
                setMeterData((prev) => {
                  const prevRoom = prev[room.id]
                  return {
                    ...prev,
                    [room.id]: {
                      ...prevRoom,
                      waterBefore: patch.waterBefore ?? prevRoom?.waterBefore ?? 0,
                      waterAfter: patch.waterAfter ?? prevRoom?.waterAfter ?? 0,
                      electricBefore: patch.electricBefore ?? prevRoom?.electricBefore ?? 0,
                      electricAfter: patch.electricAfter ?? prevRoom?.electricAfter ?? 0,
                    },
                  }
                })
              }
            }
          } catch {
            // Silently skip — user can enter manually
          }
        }))
      })
      .catch(() => {
        if (alive) void message.error('โหลดรายชื่อห้องไม่สำเร็จ')
      })
    return () => { alive = false }
  }, [apartmentId, message])

  // Persist draft whenever data changes
  useEffect(() => {
    if (!apartmentId || !roomList) return
    saveDraft(apartmentId, { month, year, timestamp: Date.now(), rooms: meterData })
  }, [apartmentId, month, year, meterData, roomList])

  // Load which rooms already have a bill for the selected period so we can
  // charge-cost the batch accurately (billed rooms regenerate free).
  useEffect(() => {
    if (!apartmentId) return
    const key = `${apartmentId}:${year}:${month}`
    let alive = true
    billsApi
      .list(apartmentId, year, month)
      .then((bills) => {
        if (!alive) return
        const ids = new Set(bills.filter((b) => b.status !== 'void').map((b) => b.roomId))
        setBilledState({ key, ids })
      })
      .catch(() => {
        if (alive) setBilledState({ key, ids: new Set() })
      })
    return () => {
      alive = false
    }
  }, [apartmentId, year, month])

  const updateMeter = useCallback(
    (roomId: string, field: keyof RoomMeterDraft, value: number) => {
      dirtyRooms.current.add(roomId)
      setMeterData((prev) => {
        const existing = prev[roomId] ?? {
          waterBefore: 0,
          waterAfter: 0,
          electricBefore: 0,
          electricAfter: 0,
        }
        return {
          ...prev,
          [roomId]: { ...existing, [field]: value },
        }
      })
    },
    [],
  )

  // Per-room custom fee editors. Fees ride inside meterData so the existing
  // localStorage draft persists them automatically.
  const addFee = useCallback((roomId: string) => {
    dirtyRooms.current.add(roomId)
    setMeterData((prev) => {
      const room = prev[roomId] ?? { waterBefore: 0, waterAfter: 0, electricBefore: 0, electricAfter: 0 }
      const fees = room.customFees ?? []
      return {
        ...prev,
        [roomId]: {
          ...room,
          customFees: [...fees, { id: crypto.randomUUID(), label: '', amount: 0 }],
        },
      }
    })
  }, [])
  const updateFee = useCallback((roomId: string, feeId: string, patch: Partial<CustomFee>) => {
    dirtyRooms.current.add(roomId)
    setMeterData((prev) => {
      const room = prev[roomId]
      if (!room?.customFees) return prev
      return {
        ...prev,
        [roomId]: {
          ...room,
          customFees: room.customFees.map((f) => (f.id === feeId ? { ...f, ...patch } : f)),
        },
      }
    })
  }, [])
  const removeFee = useCallback((roomId: string, feeId: string) => {
    dirtyRooms.current.add(roomId)
    setMeterData((prev) => {
      const room = prev[roomId]
      if (!room?.customFees) return prev
      return {
        ...prev,
        [roomId]: { ...room, customFees: room.customFees.filter((f) => f.id !== feeId) },
      }
    })
  }, [])

  // Fees that actually count: named AND non-zero.
  const effectiveFees = (m: RoomMeterDraft | undefined): CustomFee[] =>
    (m?.customFees ?? []).filter((f) => f.label.trim() !== '' && f.amount !== 0)

  // Push one room's rent override + fees to the server (best-effort) — the
  // cross-device half of the draft. Called by บันทึกค่ามิเตอร์ and by
  // save-before-create, next to the meter-readings save.
  const saveServerDraft = (roomId: string, y: number, m: number, d: RoomMeterDraft | undefined) =>
    billsApi
      .saveDraft(
        apartmentId,
        roomId,
        y,
        m,
        d?.roomPrice !== undefined && d.roomPrice >= 0 ? d.roomPrice : undefined,
        effectiveFees(d).map((f) => ({ label: f.label.trim(), amount: f.amount })),
      )
      .catch(() => {})

  const toggleRoom = useCallback(
    (roomId: string, index: number, checked: boolean, shiftKey: boolean) => {
      setSelected((prev) => {
        const next = new Set(prev)
        if (shiftKey && lastSelectedIdx !== null && roomList) {
          const start = Math.min(lastSelectedIdx, index)
          const end = Math.max(lastSelectedIdx, index)
          for (let i = start; i <= end; i++) {
            if (checked) next.add(roomList[i].id)
            else next.delete(roomList[i].id)
          }
        } else {
          if (checked) next.add(roomId)
          else next.delete(roomId)
        }
        return next
      })
      setLastSelectedIdx(index)
    },
    [roomList, lastSelectedIdx]
  )

  const selectAll = useCallback(() => {
    if (!roomList) return
    setSelected(new Set(roomList.map((r) => r.id)))
  }, [roomList])

  const selectNone = useCallback(() => {
    setSelected(new Set())
  }, [])

  // A room is free to (re)generate when it already has a bill this period
  // (regenerate) or was just generated in this session.
  const billedReady = billedState.key === `${apartmentId}:${year}:${month}`
  const isFreeToRegen = (roomId: string) =>
    generatedRooms.has(roomId) || (billedReady && billedState.ids.has(roomId))
  // How many of the SELECTED rooms would actually be charged (1 credit each).
  // Until the billed list loads, assume every selected room is chargeable
  // (conservative, so we never under-state the cost).
  const chargeableSelected = [...selected].filter((id) => !isFreeToRegen(id)).length
  const afterBalance = credits - chargeableSelected
  const notEnoughCredits = chargeableSelected > credits

  const yearOptions = useMemo(() => {
    const current = dayjs().year()
    return Array.from({ length: 6 }, (_, i) => current - 2 + i).map((y) => ({
      value: y,
      label: `${y + 543} (${y})`,
    }))
  }, [])

  const monthOptions = useMemo(
    () => THAI_MONTHS.map((label, i) => ({ value: i + 1, label })),
    [],
  )

  async function handlePeriodChange(newMonth: number, newYear: number) {
    setMonth(newMonth)
    setYear(newYear)
    if (!roomList) return

    // The METER fields belong to a billing period, so they refresh from the
    // server for the new period. But the rent override and custom fees are
    // owner-typed, period-agnostic entries — wiping them here was why bills
    // didn't match the screen after touching the month selector.
    const freshData: Record<string, RoomMeterDraft> = {}

    // Fetch all rooms in parallel for speed
    await Promise.all(
      roomList.map(async (room) => {
        try {
          const readings = await billsApi.getMeterReadings(apartmentId, room.id, newYear, newMonth)
          const patch: Partial<RoomMeterDraft> = {}
          if (readings.length > 0) {
            for (const rd of readings) {
              const kind = classifyMeterItem(rd.itemId)
              if (kind === 'water') {
                patch.waterBefore = rd.before
                if (rd.after !== undefined) patch.waterAfter = rd.after
              } else if (kind === 'electric') {
                patch.electricBefore = rd.before
                if (rd.after !== undefined) patch.electricAfter = rd.after
              }
            }
          }
          freshData[room.id] = {
            waterBefore: patch.waterBefore ?? 0,
            waterAfter: patch.waterAfter ?? 0,
            electricBefore: patch.electricBefore ?? 0,
            electricAfter: patch.electricAfter ?? 0,
          }
        } catch {
          // Fallback on error
          freshData[room.id] = {
            waterBefore: 0,
            waterAfter: 0,
            electricBefore: 0,
            electricAfter: 0,
          }
        }
      })
    )

    setMeterData((prev) => {
      const merged: Record<string, RoomMeterDraft> = {}
      for (const room of roomList) {
        const fetched = freshData[room.id] ?? {
          waterBefore: 0, waterAfter: 0, electricBefore: 0, electricAfter: 0,
        }
        merged[room.id] = {
          ...fetched,
          roomPrice: prev[room.id]?.roomPrice,
          customFees: prev[room.id]?.customFees,
        }
      }
      return merged
    })
    // New period, fresh slate for the meter fields — future autofill may fill
    // untouched rows again.
    dirtyRooms.current.clear()
    // …and pull the server-side rent/fee drafts for the new period.
    void mergeServerDrafts(newYear, newMonth)
  }

  const waterItem = useMemo(
    () => tpl?.items.find((i) => i.hasMeter && (i.id === 'water' || i.label.includes('น้ำ') || i.label.includes('ประปา'))),
    [tpl],
  )
  const electricItem = useMemo(
    () => tpl?.items.find((i) => i.hasMeter && (i.id === 'electric' || i.label.includes('ไฟ'))),
    [tpl],
  )
  const rentItem = useMemo(() => tpl?.items.find((i) => i.id === 'rent' || i.label.includes('เช่า')), [tpl])

  function roomTotal(room: Room): number {
    if (!tpl) return 0
    const m = meterData[room.id] ?? { waterBefore: 0, waterAfter: 0, electricBefore: 0, electricAfter: 0 }
    return tpl.items.reduce((sum, item) => {
      let qty = item.defaultQty
      let unitPrice = item.unitPrice

      if (item.hasMeter) {
        if (waterItem && item.id === waterItem.id) {
          qty = Math.max(0, (m.waterAfter ?? 0) - (m.waterBefore ?? 0))
        } else if (electricItem && item.id === electricItem.id) {
          qty = Math.max(0, (m.electricAfter ?? 0) - (m.electricBefore ?? 0))
        }
      }

      if (rentItem && item.id === rentItem.id) {
        unitPrice = effectiveRent(room, m)
      }

      return sum + computeLineTotal({ ...item, unitPrice }, qty)
    }, 0) + effectiveFees(m).reduce((sum, f) => sum + f.amount, 0)
  }

  function notifyOutOfCredits() {
    modal.warning({
      title: isOwner ? 'เครดิตไม่พอสำหรับออกบิล' : 'เครดิตของเจ้าของหอไม่พอ',
      content: isOwner
        ? `การออกบิลใหม่ใช้ ${rates.billCharge} เครดิตต่อห้อง (ออกบิลซ้ำของเดือนเดิมไม่เสียเครดิต) ` +
          'กรุณาเติมเครดิตก่อน แล้วลองอีกครั้ง'
        : 'บิลทุกใบจะหักจากเครดิตของเจ้าของหอ และขณะนี้เครดิตของเจ้าของหอไม่พอ ' +
          `(ออกบิลใหม่ใช้ ${rates.billCharge} เครดิตต่อห้อง) กรุณาแจ้งเจ้าของหอให้เติมเครดิตก่อน`,
      okText: 'รับทราบ',
    })
  }

  // The per-row preview/print buttons both PERSIST the bill (and charge 1
  // credit if it's a new room-month), same as the batch button — so prompt for
  // the credit cost first. Returns true to proceed. Free regenerates (already
  // billed this period, or generated this session) skip the prompt; an empty
  // balance shows the top-up notice instead.
  async function confirmRoomCharge(room: Room): Promise<boolean> {
    if (isFreeToRegen(room.id)) return true
    if (outOfCredits) {
      notifyOutOfCredits()
      return false
    }
    return new Promise<boolean>((resolve) => {
      modal.confirm({
        title: `ออกบิลห้อง ${room.number} · ใช้ ${rates.billCharge} เครดิต`,
        content: (
          <div className="text-sm text-slate-500">
            เครดิตคงเหลือ{' '}
            <strong className="text-slate-700">{credits.toLocaleString('th-TH')}</strong> → หลังหัก{' '}
            <strong className="text-slate-700">{(credits - rates.billCharge).toLocaleString('th-TH')}</strong>
          </div>
        ),
        okText: 'ออกบิล',
        cancelText: 'ยกเลิก',
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      })
    })
  }

  async function handleGenerate(
    room: Room,
    previewOnly = false,
  ): Promise<{ bill: GeneratedBill | null; charged: boolean; insufficient: boolean }> {
    if (!tpl) return { bill: null, charged: false, insufficient: false }
    setGenerating(room.id)
    try {
      const m = meterData[room.id] ?? { waterBefore: 0, waterAfter: 0, electricBefore: 0, electricAfter: 0 }
      const meterReadings: MeterReading[] = []
      if (waterItem) {
        meterReadings.push({ itemId: waterItem.id, before: m.waterBefore, after: m.waterAfter })
      }
      if (electricItem) {
        meterReadings.push({ itemId: electricItem.id, before: m.electricBefore, after: m.electricAfter })
      }

      const itemOverrides: ItemOverride[] = []
      if (rentItem) {
        // Always send the resolved rent explicitly. The server would
        // otherwise apply room.roomPrice on its own, which is one step
        // DOWN the chain from "last bill" — sending it makes what the grid
        // shows exactly what gets billed (and synced back to the room).
        itemOverrides.push({ itemId: rentItem.id, unitPrice: effectiveRent(room, m) })
      }

      // Owner's safeguard: persist the typed meter values BEFORE creating,
      // so the saved readings always match what was on screen — even if the
      // create fails partway (credits, network) or the grid is refreshed
      // afterwards. Best-effort: the create itself snapshots the same
      // readings, so a failed pre-save must not block the bill.
      if (meterReadings.length > 0) {
        await billsApi
          .saveMeterReadings(apartmentId, room.id, year, month, meterReadings)
          .catch(() => { /* create still carries the readings */ })
      }
      // Same for the rent override + fees (the server clears this draft
      // once the bill exists — the bill becomes the record).
      await saveServerDraft(room.id, year, month, m)

      // Use the new persisted bill API
      const req: CreateBillRequest = {
        roomId: room.id,
        month,
        year,
        billDate: dayjs().format('YYYY-MM-DD'),
        meterReadings,
        itemOverrides,
        extraItems: effectiveFees(m).map((f) => ({ label: f.label.trim(), amount: f.amount })),
      }

      const { bill, creditCharged } = await billsApi.create(apartmentId, req)

      // Convert persisted Bill → GeneratedBill for print view. The `id`
      // is carried through so the batch-send-LINE action in BillPrintView
      // can target each persisted bill via its ID.
      const generatedBill: GeneratedBill = {
        id: bill.id,
        title: bill.templateSnapshot.title,
        businessName: bill.templateSnapshot.businessName,
        address: bill.templateSnapshot.address,
        contactLine: bill.templateSnapshot.contactLine,
        logoDataUrl: bill.templateSnapshot.logoDataUrl,
        logoSize: bill.templateSnapshot.logoSize,
        bankAccountName: bill.templateSnapshot.bankAccountName,
        bankAccountNumber: bill.templateSnapshot.bankAccountNumber,
        bankName: bill.templateSnapshot.bankName,
        dueNotice: bill.templateSnapshot.dueNotice,
        lateFeeNotice: bill.templateSnapshot.lateFeeNotice,
        qrDataUrl: bill.templateSnapshot.qrDataUrl,
        qrCaption: bill.templateSnapshot.qrCaption,
        roomNumber: bill.roomNumber,
        tenantName: bill.tenantName,
        month: bill.month,
        year: bill.year,
        billDate: bill.billDate,
        billNumber: bill.billNumber,
        lines: bill.lines,
        grandTotal: bill.grandTotal,
      }

      if (!previewOnly) {
        setGeneratedRooms((prev) => new Set(prev).add(room.id))
      }
      // The bill just created IS now this room's "last bill" — and the server
      // synced the room's special price to its rent. Refresh both sources so
      // the grid keeps showing the same number after the draft is cleared.
      const rentLine = bill.lines.find((l) => l.itemId === 'rent')
      if (rentLine) {
        setLastRent((prev) => ({ ...prev, [room.id]: rentLine.unitPrice }))
        setRoomList((prev) =>
          prev?.map((r) => (r.id === room.id ? { ...r, roomPrice: rentLine.unitPrice } : r)) ?? prev,
        )
      }
      return { bill: generatedBill, charged: creditCharged, insufficient: false }
    } catch (err) {
      // Out of credits — caller decides how to surface it (and stops a batch).
      const apiErr = err as { code?: string; message?: string }
      if (apiErr.code === 'insufficient_credit') {
        return { bill: null, charged: false, insufficient: true }
      }
      void message.error(apiErr.message ?? 'สร้างบิลไม่สำเร็จ')
      return { bill: null, charged: false, insufficient: false }
    } finally {
      setGenerating(null)
    }
  }

  async function handleGenerateSelected() {
    if (!roomList || !tpl) return
    const rooms = roomList.filter((r) => selected.has(r.id))
    if (rooms.length === 0) return

    // Guard: never start a batch we can't finish (the button is also disabled,
    // this is the backstop).
    if (notEnoughCredits) {
      notifyOutOfCredits()
      return
    }

    const freeCount = rooms.length - chargeableSelected
    const confirmed = await new Promise<boolean>((resolve) => {
      modal.confirm({
        title: `สร้างบิล ${rooms.length} ห้อง?`,
        content: (
          <div className="text-sm">
            {chargeableSelected === 0 ? (
              <div>ทุกห้องที่เลือกเคยออกบิลของเดือนนี้แล้ว — ออกซ้ำให้ฟรี ไม่หักเครดิต</div>
            ) : (
              <>
                <div>
                  จะหัก <strong>{chargeableSelected * rates.billCharge}</strong> เครดิต ({rates.billCharge} เครดิต/ห้อง)
                  {freeCount > 0 && (
                    <span className="text-slate-500"> · {freeCount} ห้องออกซ้ำฟรี</span>
                  )}
                </div>
                <div className="mt-1 text-slate-500">
                  เครดิตคงเหลือ <strong>{credits.toLocaleString('th-TH')}</strong> → หลังหัก{' '}
                  <strong className="text-slate-700">
                    {afterBalance.toLocaleString('th-TH')}
                  </strong>
                </div>
              </>
            )}
          </div>
        ),
        okText: 'สร้างบิล',
        cancelText: 'ยกเลิก',
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      })
    })
    if (!confirmed) return

    const bills: GeneratedBill[] = []
    let anyCharged = false
    let ranOut = false
    for (const room of rooms) {
      const res = await handleGenerate(room)
      if (res.insufficient) {
        ranOut = true
        break
      }
      if (res.charged) anyCharged = true
      if (res.bill) bills.push(res.bill)
    }
    if (anyCharged) refreshBalance()
    if (bills.length > 0) {
      void message.success(`สร้างบิลสำเร็จ ${bills.length} ห้อง`)
      onGenerated(bills)
    }
    if (ranOut) notifyOutOfCredits()
  }

  // Save the typed meter values to the SERVER without creating any bill (and
  // without touching credits) — the จดมิเตอร์ walk: note meters room by room,
  // save, come back later. The saved values feed the same meter_readings rows
  // the autofill reads, so they reappear on ANY device (the localStorage draft
  // is this-device-only) and the eventual bill overwrites the same keys.
  async function handleSaveMeters() {
    if (!roomList || !tpl) return
    if (!waterItem && !electricItem) {
      void message.warning('เทมเพลตนี้ไม่มีรายการที่ใช้มิเตอร์')
      return
    }
    // Only rooms with SOMETHING entered/carried — writing 0/0 rows for
    // untouched rooms would shadow next load's previous-month carry-over.
    // A room with only a typed rent or a custom fee (meters still 0) counts
    // too: that's exactly what must reach the server for another device.
    const rooms = roomList.filter((r) => {
      if (!selected.has(r.id)) return false
      const m = meterData[r.id]
      return (
        m &&
        ((m.waterBefore ?? 0) > 0 || (m.waterAfter ?? 0) > 0 ||
          (m.electricBefore ?? 0) > 0 || (m.electricAfter ?? 0) > 0 ||
          (m.roomPrice !== undefined && m.roomPrice >= 0) ||
          effectiveFees(m).length > 0)
      )
    })
    if (rooms.length === 0) {
      void message.warning('ยังไม่มีค่ามิเตอร์ให้บันทึก — กรอกเลขมิเตอร์ก่อน')
      return
    }
    setSavingMeters(true)
    let saved = 0
    let failed = 0
    try {
      for (const room of rooms) {
        const m = meterData[room.id]
        const readings: MeterReading[] = []
        if (waterItem) {
          readings.push({ itemId: waterItem.id, before: m.waterBefore ?? 0, after: m.waterAfter ?? 0 })
        }
        if (electricItem) {
          readings.push({ itemId: electricItem.id, before: m.electricBefore ?? 0, after: m.electricAfter ?? 0 })
        }
        try {
          // Meter rows only when there are real meter values — a fee-only
          // room must not write 0/0 rows that would shadow the carry-over.
          const hasMeters =
            (m.waterBefore ?? 0) > 0 || (m.waterAfter ?? 0) > 0 ||
            (m.electricBefore ?? 0) > 0 || (m.electricAfter ?? 0) > 0
          if (hasMeters) {
            await billsApi.saveMeterReadings(apartmentId, room.id, year, month, readings)
          }
          // The other half of the draft — rent override + custom fees — so
          // they're on the server too, not just in this browser.
          await saveServerDraft(room.id, year, month, m)
          saved++
        } catch {
          failed++
        }
      }
      if (saved > 0) {
        void message.success(`บันทึกค่ามิเตอร์และรายการ ${saved} ห้องแล้ว (ยังไม่สร้างบิล ไม่หักเครดิต)`)
      }
      if (failed > 0) {
        void message.error(`บันทึกไม่สำเร็จ ${failed} ห้อง — ลองอีกครั้ง`)
      }
    } finally {
      setSavingMeters(false)
    }
  }

  function handleClearDraft() {
    clearDraft(apartmentId)
    setGeneratedRooms(new Set())
    void handlePeriodChange(month, year)
    void message.info('ล้างข้อมูลเรียบร้อย')
  }

  if (!tpl) return null

  if (!roomList) {
    return <Skeleton active paragraph={{ rows: 6 }} />
  }

  if (roomList.length === 0) {
    // Empty after filtering — every room is either vacant or only reserved.
    return (
      <Card className="border-sky-900/10">
        <div className="py-8 text-center">
          <div className="mb-2 text-3xl">🏚️</div>
          <Text strong className="block text-base">ยังไม่มีห้องที่มีผู้เช่า</Text>
          <Text type="secondary" className="text-sm">
            บิลรายเดือนจะออกได้เฉพาะห้องที่มีผู้เช่าแล้ว — ห้องว่างและห้องที่ยังจองล่วงหน้าจะถูกซ่อนจากหน้านี้
          </Text>
        </div>
      </Card>
    )
  }

  const creditNotice = credits < 10 && (
    <Alert
      type={outOfCredits ? 'error' : 'warning'}
      showIcon
      message={
        outOfCredits
          ? isOwner
            ? 'เครดิตหมด'
            : 'เครดิตของเจ้าของหอหมด'
          : `${isOwner ? 'เครดิตใกล้หมด' : 'เครดิตของเจ้าของหอใกล้หมด'} — เหลือ ${credits.toLocaleString('th-TH')}`
      }
      description={
        isOwner
          ? outOfCredits
            ? `การออกบิลใหม่ใช้ ${rates.billCharge} เครดิตต่อห้อง กรุณาเติมเครดิตเพื่อออกบิลใหม่`
            : `การออกบิลใหม่ใช้ ${rates.billCharge} เครดิตต่อห้อง (ออกบิลซ้ำของเดือนเดิมไม่เสียเครดิต)`
          : outOfCredits
            ? 'บิลทุกใบหักจากเครดิตของเจ้าของหอ — กรุณาแจ้งเจ้าของหอให้เติมเครดิต'
            : `บิลทุกใบหักจากเครดิตของเจ้าของหอ (ออกบิลใหม่ใช้ ${rates.billCharge} เครดิต/ห้อง)`
      }
    />
  )

  // Month + year on ONE line at every width: label, then two selects that
  // split the remaining room on phones and sit at a fixed width on desktop.
  const periodPicker = (
    <div className="flex w-full items-center gap-2 sm:w-auto">
      <Text strong className="shrink-0">📅 เดือน</Text>
      <Select
        value={month}
        onChange={(m) => handlePeriodChange(m, year)}
        options={monthOptions}
        className="!min-w-0 !flex-1 sm:!w-[120px] sm:!flex-none"
      />
      <Select
        value={year}
        onChange={(y) => handlePeriodChange(month, y)}
        options={yearOptions}
        className="!min-w-0 !flex-1 sm:!w-[120px] sm:!flex-none"
      />
    </div>
  )

  // ─── Single-room view: the bill, laid out as a bill ───────────────────────
  //
  // Same meterData / dirtyRooms / effectiveRent / custom fees / draft /
  // handleGenerate as the grid — this is a second VIEW of the one engine,
  // not a second implementation. Every value typed here is what the batch
  // grid shows for this room, and vice-versa.
  if (mode === 'single') {
    const room = roomList.find((r) => r.id === singleRoomId) ?? null
    const m = room
      ? (meterData[room.id] ?? { waterBefore: 0, waterAfter: 0, electricBefore: 0, electricAfter: 0 })
      : undefined
    const total = room ? roomTotal(room) : 0
    const alreadyBilled = room ? isFreeToRegen(room.id) : false
    const rent = room ? effectiveRent(room, m) : 0
    const waterUsage = Math.max(0, (m?.waterAfter ?? 0) - (m?.waterBefore ?? 0))
    const electricUsage = Math.max(0, (m?.electricAfter ?? 0) - (m?.electricBefore ?? 0))
    const waterAmount = waterItem ? computeLineTotal(waterItem, waterUsage) : 0
    const electricAmount = electricItem ? computeLineTotal(electricItem, electricUsage) : 0
    const fees = effectiveFees(m)
    const rentSource =
      m?.roomPrice !== undefined && m.roomPrice >= 0
        ? 'ราคาที่คุณกรอกเอง'
        : room && lastRent[room.id] !== undefined
          ? 'ราคาตามบิลล่าสุดของห้องนี้'
          : room && room.roomPrice != null && room.roomPrice >= 0
            ? 'ราคาพิเศษของห้องนี้'
            : apartment?.monthlyRate
              ? 'ราคามาตรฐานของหอพัก'
              : 'ราคาตามรูปแบบบิล'

    const roomOptions = roomList.map((r) => {
      const billed = isFreeToRegen(r.id)
      return {
        value: r.id,
        label: (
          <span className="flex min-w-0 items-center justify-between gap-3">
            <span className="min-w-0 truncate">
              <span className="font-medium">{r.number}</span>
              <span className="ml-2 text-slate-500">{r.tenantName}</span>
            </span>
            {/* Status must never be the part that gets cut off. */}
            <span className={`shrink-0 whitespace-nowrap text-[11px] ${billed ? 'text-emerald-600' : 'text-slate-400'}`}>
              {billed ? '● ออกบิลแล้ว' : '○ ยังไม่ออกบิล'}
            </span>
          </span>
        ),
        searchText: `${r.number} ${r.tenantName}`,
      }
    })

    const meterRow = (
      icon: React.ReactNode,
      label: string,
      unitPrice: number,
      before: number,
      after: number,
      usage: number,
      amount: number,
      onBefore: (v: number) => void,
      onAfter: (v: number) => void,
      minCharge?: number | null,
    ) => (
      <div className="grid grid-cols-1 gap-3 border-t border-slate-100 py-3 @lg:grid-cols-[1.4fr_1fr_1fr_1fr_1fr] @lg:items-center">
        <div>
          <div className="font-medium text-slate-800">
            {icon} {label}
          </div>
          <div className="text-xs text-slate-500">
            หน่วยละ {unitPrice.toLocaleString('th-TH')} บาท
            {minCharge ? ` · ขั้นต่ำ ${minCharge.toLocaleString('th-TH')} บาท` : ''}
          </div>
        </div>
        <div>
          <div className="mb-0.5 text-[11px] text-slate-500">เลขก่อน</div>
          <InputNumber min={0} value={before} onChange={(v) => onBefore(v ?? 0)} className="!w-full" />
        </div>
        <div>
          <div className="mb-0.5 text-[11px] text-slate-500">เลขหลัง</div>
          <InputNumber min={0} value={after} onChange={(v) => onAfter(v ?? 0)} className="!w-full" />
        </div>
        <div className="text-sm @lg:text-center">
          <span className="text-[11px] text-slate-500 @lg:block">ใช้ไป </span>
          <span className="font-medium tabular-nums">{usage.toLocaleString('th-TH')}</span>
          <span className="text-slate-500"> หน่วย</span>
        </div>
        <div className="text-right text-base font-medium tabular-nums text-slate-800">
          {amount.toLocaleString('th-TH', { minimumFractionDigits: 2 })}
        </div>
      </div>
    )

    return (
      <div className="space-y-4">
        {creditNotice}

        {/* Who + when — the two things that make a bill a bill. */}
        <Card size="small" className="border-sky-900/10">
          <div className="flex flex-wrap items-end justify-between gap-3">
            <div className="min-w-[260px] flex-1">
              <div className="mb-1 text-xs font-medium text-slate-500">ห้อง</div>
              <Select
                showSearch
                placeholder="เลือกห้องเพื่อเริ่มกรอกบิล"
                value={singleRoomId ?? undefined}
                onChange={(v) => setSingleRoomId(v)}
                options={roomOptions}
                optionFilterProp="searchText"
                className="!w-full"
                size="large"
                popupMatchSelectWidth={false}
                // Closed state: room number + status only. The tenant's name
                // is repeated in the invoice head right below, and a long
                // name here would push the status off the end on a phone.
                labelRender={({ value }) => {
                  const r = roomList.find((x) => x.id === value)
                  if (!r) return null
                  const billed = isFreeToRegen(r.id)
                  return (
                    <span className="flex items-center gap-2">
                      <span className="font-medium">ห้อง {r.number}</span>
                      <span className={`text-xs ${billed ? 'text-emerald-600' : 'text-slate-400'}`}>
                        {billed ? '● ออกบิลแล้ว' : '○ ยังไม่ออกบิล'}
                      </span>
                    </span>
                  )
                }}
              />
            </div>
            {periodPicker}
          </div>
        </Card>

        {!room ? (
          <Card className="border-dashed border-sky-900/20">
            <div className="py-10 text-center">
              <HomeOutlined className="mb-2 block text-3xl text-slate-300" />
              <Text strong className="block text-base">เลือกห้องเพื่อเริ่มกรอกบิล</Text>
              <Text type="secondary" className="text-sm">
                {roomList.length} ห้องมีผู้เช่า · {roomList.filter((r) => isFreeToRegen(r.id)).length} ห้องออกบิลเดือนนี้แล้ว
              </Text>
            </div>
          </Card>
        ) : (
          <Card className="@container border-sky-900/10 !p-0" styles={{ body: { padding: 0 } }}>
            {/* Ledger head — reads like the top of the invoice itself. */}
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-t-lg bg-[#1e5a8a] px-5 py-3 text-white">
              <div>
                <div className="text-lg font-semibold leading-tight">ห้อง {room.number}</div>
                <div className="text-sm text-sky-100">{room.tenantName}</div>
              </div>
              <div className="text-sm text-sky-100 @md:text-right">
                <div>บิลประจำเดือน {monthOptions.find((o) => o.value === month)?.label} {year + 543}</div>
                {alreadyBilled ? (
                  <Tag color="success" className="!mr-0 !mt-1">ออกบิลเดือนนี้แล้ว — สร้างซ้ำไม่เสียเครดิต</Tag>
                ) : (
                  <div className="mt-1 text-xs">ยังไม่ออกบิล · ใช้ {rates.billCharge} เครดิต</div>
                )}
              </div>
            </div>

            <div className="px-5 pb-2">
              {/* Rent line */}
              {rentItem && (
                <div className="grid grid-cols-1 gap-3 py-3 @lg:grid-cols-[1.4fr_2fr_1fr_1fr] @lg:items-center">
                  <div>
                    <div className="font-medium text-slate-800">{rentItem.label}</div>
                    <div className="text-xs text-slate-500">{rentSource}</div>
                  </div>
                  <div className="@lg:col-span-2">
                    <div className="mb-0.5 text-[11px] text-slate-500">ค่าเช่าเดือนนี้ (บาท)</div>
                    <InputNumber
                      min={0}
                      value={rent}
                      onChange={(v) => updateMeter(room.id, 'roomPrice', v ?? 0)}
                      className="!w-full @lg:!w-56"
                      size="large"
                    />
                    <div className="mt-1 text-[11px] text-slate-400">
                      เปลี่ยนตรงนี้แล้วสร้างบิล — ราคาพิเศษของห้องจะอัปเดตตามอัตโนมัติ
                    </div>
                  </div>
                  <div className="text-right text-base font-medium tabular-nums text-slate-800">
                    {rent.toLocaleString('th-TH', { minimumFractionDigits: 2 })}
                  </div>
                </div>
              )}

              {waterItem &&
                meterRow(
                  <ExperimentOutlined />,
                  waterItem.label,
                  waterItem.unitPrice,
                  m?.waterBefore ?? 0,
                  m?.waterAfter ?? 0,
                  waterUsage,
                  waterAmount,
                  (v) => updateMeter(room.id, 'waterBefore', v),
                  (v) => updateMeter(room.id, 'waterAfter', v),
                  waterItem.minCharge,
                )}
              {electricItem &&
                meterRow(
                  <ThunderboltOutlined />,
                  electricItem.label,
                  electricItem.unitPrice,
                  m?.electricBefore ?? 0,
                  m?.electricAfter ?? 0,
                  electricUsage,
                  electricAmount,
                  (v) => updateMeter(room.id, 'electricBefore', v),
                  (v) => updateMeter(room.id, 'electricAfter', v),
                  electricItem.minCharge,
                )}

              {/* Other template lines (non-metered, non-rent) */}
              {tpl?.items
                .filter((i) => !i.hasMeter && i.id !== rentItem?.id)
                .map((i) => (
                  <div key={i.id} className="flex items-center justify-between border-t border-slate-100 py-3">
                    <div>
                      <div className="font-medium text-slate-800">{i.label}</div>
                      <div className="text-xs text-slate-500">
                        {i.defaultQty} × {i.unitPrice.toLocaleString('th-TH')} บาท
                      </div>
                    </div>
                    <div className="text-base font-medium tabular-nums text-slate-800">
                      {computeLineTotal(i, i.defaultQty).toLocaleString('th-TH', { minimumFractionDigits: 2 })}
                    </div>
                  </div>
                ))}

              {/* Custom fees — inline, editable, this room this month only */}
              <div className="border-t border-slate-100 py-3">
                <div className="mb-2 flex items-center justify-between">
                  <div>
                    <div className="font-medium text-slate-800">ค่าอื่น ๆ เดือนนี้</div>
                    <div className="text-xs text-slate-500">ค่าซ่อม ค่าปรับ หรือส่วนลด (ใส่ติดลบ) — เฉพาะห้องนี้ เดือนนี้</div>
                  </div>
                  <Button size="small" icon={<PlusOutlined />} onClick={() => addFee(room.id)}>
                    เพิ่มรายการ
                  </Button>
                </div>
                {(m?.customFees ?? []).length === 0 ? (
                  <div className="text-xs text-slate-400">ไม่มี</div>
                ) : (
                  <div className="space-y-2">
                    {(m?.customFees ?? []).map((f) => (
                      <div key={f.id} className="flex flex-wrap items-center gap-2">
                        <Input
                          placeholder="รายการ เช่น ค่าซ่อมก๊อกน้ำ"
                          value={f.label}
                          onChange={(e) => updateFee(room.id, f.id, { label: e.target.value })}
                          className="!flex-1 !min-w-[180px]"
                        />
                        <InputNumber
                          placeholder="บาท"
                          value={f.amount}
                          onChange={(v) => updateFee(room.id, f.id, { amount: v ?? 0 })}
                          className="!w-32"
                        />
                        <Button
                          type="text"
                          danger
                          icon={<DeleteOutlined />}
                          onClick={() => removeFee(room.id, f.id)}
                          aria-label="ลบรายการ"
                        />
                      </div>
                    ))}
                  </div>
                )}
              </div>

              {/* Total */}
              <div className="flex items-center justify-between border-t-2 border-slate-800 py-4">
                <div className="text-base font-semibold text-slate-800">รวมทั้งสิ้น</div>
                <div className="text-2xl font-semibold tabular-nums text-[#1e5a8a]">
                  {total.toLocaleString('th-TH', { minimumFractionDigits: 2 })} <span className="text-base font-normal text-slate-500">บาท</span>
                </div>
              </div>
              {fees.length > 0 && (
                <div className="-mt-2 pb-2 text-right text-xs text-slate-500">
                  รวมค่าอื่น ๆ {fees.length} รายการ ({fees.reduce((s, f) => s + f.amount, 0).toLocaleString('th-TH')} บาท)
                </div>
              )}
            </div>

            {/* Actions. Phone: the two secondaries share one line and the
                primary spans full width beneath (thumb zone). Desktop: all
                three right-aligned on one line. */}
            <div className="grid grid-cols-2 gap-2 rounded-b-lg border-t border-slate-100 bg-slate-50 px-4 py-3 @lg:flex @lg:items-center @lg:justify-end @lg:px-5">
              <Button
                icon={<SaveOutlined />}
                loading={savingMeters}
                onClick={async () => {
                  if (!waterItem && !electricItem) return
                  setSavingMeters(true)
                  try {
                    const readings: MeterReading[] = []
                    if (waterItem) readings.push({ itemId: waterItem.id, before: m?.waterBefore ?? 0, after: m?.waterAfter ?? 0 })
                    if (electricItem) readings.push({ itemId: electricItem.id, before: m?.electricBefore ?? 0, after: m?.electricAfter ?? 0 })
                    await billsApi.saveMeterReadings(apartmentId, room.id, year, month, readings)
                    await saveServerDraft(room.id, year, month, m)
                    void message.success(`บันทึกค่ามิเตอร์และรายการของห้อง ${room.number} แล้ว`)
                  } catch {
                    void message.error('บันทึกค่ามิเตอร์ไม่สำเร็จ')
                  } finally {
                    setSavingMeters(false)
                  }
                }}
              >
                บันทึกค่ามิเตอร์
              </Button>
              <Button
                icon={<EyeOutlined />}
                loading={generating === room.id}
                onClick={async () => {
                  const res = await handleGenerate(room, true)
                  if (res.bill) setPreviewBill(res.bill)
                }}
              >
                ดูตัวอย่างก่อนสร้าง
              </Button>
              <Button
                type="primary"
                size="large"
                icon={<PrinterOutlined />}
                loading={generating === room.id}
                disabled={outOfCredits && !alreadyBilled}
                className="col-span-2 @lg:col-span-1"
                onClick={async () => {
                  if (!(await confirmRoomCharge(room))) return
                  const res = await handleGenerate(room)
                  if (res.insufficient) return notifyOutOfCredits()
                  if (res.charged) refreshBalance()
                  if (res.bill) {
                    void message.success(`สร้างบิลห้อง ${room.number} แล้ว`)
                    onGenerated([res.bill])
                  }
                }}
              >
                {alreadyBilled ? `สร้างบิลห้อง ${room.number} ใหม่` : `สร้างบิลห้อง ${room.number}`}
              </Button>
            </div>
          </Card>
        )}

        {/* Same full-page preview as the grid (LINE send + download included). */}
        <Modal
          open={previewBill !== null}
          footer={null}
          onCancel={() => setPreviewBill(null)}
          width="100%"
          className="!m-0 !max-w-full !p-0"
          styles={{ body: { padding: 0, minHeight: '100vh', backgroundColor: '#f1f5f9' } }}
          destroyOnClose
          closeIcon={null}
        >
          {previewBill && (
            <BillPrintView
              bills={[previewBill]}
              onBack={() => setPreviewBill(null)}
              creditPerBill={tpl?.slipVerifyEnabled ? rates.lineSendVerifiedCharge : rates.lineSendCharge}
              onCreditsChanged={refreshBalance}
            />
          )}
        </Modal>
      </div>
    )
  }

  return (
    <div className="@container space-y-4">
      {/* Credit notice — only when low/empty so it doesn't nag at healthy balances. */}
      {credits < 10 && (
        <Alert
          type={outOfCredits ? 'error' : 'warning'}
          showIcon
          message={
            outOfCredits
              ? isOwner
                ? 'เครดิตหมด'
                : 'เครดิตของเจ้าของหอหมด'
              : `${isOwner ? 'เครดิตใกล้หมด' : 'เครดิตของเจ้าของหอใกล้หมด'} — เหลือ ${credits.toLocaleString('th-TH')}`
          }
          description={
            isOwner
              ? outOfCredits
                ? `การออกบิลใหม่ใช้ ${rates.billCharge} เครดิตต่อห้อง กรุณาเติมเครดิตเพื่อออกบิลใหม่`
                : `การออกบิลใหม่ใช้ ${rates.billCharge} เครดิตต่อห้อง (ออกบิลซ้ำของเดือนเดิมไม่เสียเครดิต)`
              : outOfCredits
                ? 'บิลทุกใบหักจากเครดิตของเจ้าของหอ — กรุณาแจ้งเจ้าของหอให้เติมเครดิต'
                : `บิลทุกใบหักจากเครดิตของเจ้าของหอ (ออกบิลใหม่ใช้ ${rates.billCharge} เครดิต/ห้อง)`
          }
        />
      )}

      {/* Period & Controls */}
      <Card size="small" className="border-sky-900/10">
        <div className="flex flex-wrap items-center justify-between gap-3">
          {periodPicker}
          <Space wrap size={[6, 6]}>
            <Button size="small" onClick={selectAll}>เลือกทั้งหมด</Button>
            <Button size="small" onClick={selectNone}>ยกเลิกทั้งหมด</Button>
            <Button size="small" danger onClick={handleClearDraft}>ล้างข้อมูล</Button>
          </Space>
        </div>
      </Card>

      {/* All Rooms Table */}
      <div className="@container space-y-2">
        {/* Header */}
        <div
          className="hidden rounded-t-xl bg-[#1e5a8a] px-4 py-2.5 text-xs font-medium text-white @2xl:grid @2xl:gap-2"
          style={{ gridTemplateColumns: '32px 2fr 1.5fr 1fr 1fr 1fr 1fr 110px' }}
        >
          <div></div>
          <div>ห้อง / ผู้เช่า</div>
          <div className="text-center">ค่าเช่า</div>
          <div className="text-center">
            <ExperimentOutlined className="mr-1" />น้ำ ก่อน
          </div>
          <div className="text-center">
            <ExperimentOutlined className="mr-1" />น้ำ หลัง
          </div>
          <div className="text-center">
            <ThunderboltOutlined className="mr-1" />ไฟ ก่อน
          </div>
          <div className="text-center">
            <ThunderboltOutlined className="mr-1" />ไฟ หลัง
          </div>
          <div className="text-right">รวม</div>
        </div>

        {/* Room Rows */}
        {roomList.map((room, idx) => {
          const m = meterData[room.id] ?? { waterBefore: 0, waterAfter: 0, electricBefore: 0, electricAfter: 0 }
          const total = roomTotal(room)
          const isSelected = selected.has(room.id)
          const isDone = generatedRooms.has(room.id)

          return (
            <div
              key={room.id}
              className={`rounded-lg border p-3 transition-all @2xl:grid @2xl:items-center @2xl:gap-2 @2xl:p-2 ${isDone
                  ? 'border-emerald-200 bg-emerald-50/50'
                  : isSelected
                    ? 'border-sky-200 bg-sky-50/30'
                    : 'border-slate-200 bg-white'
                } ${idx % 2 === 1 ? '@2xl:bg-slate-50/40' : ''}`}
              style={{ gridTemplateColumns: '32px 2fr 1.5fr 1fr 1fr 1fr 1fr 110px' }}
            >
              {/* Select checkbox */}
              <div className="mb-2 @2xl:mb-0">
                <Checkbox
                  checked={isSelected}
                  onChange={(e) => toggleRoom(room.id, idx, e.target.checked, (e.nativeEvent as PointerEvent).shiftKey)}
                />
              </div>

              {/* Room info */}
              <div className="mb-2 min-w-0 @2xl:mb-0">
                <div className="flex items-center gap-2">
                  <Text strong className="truncate text-[#1e5a8a]">{room.number}</Text>
                  {isDone && <CheckCircleOutlined className="text-emerald-500 flex-shrink-0" />}
                </div>
                <div className="truncate text-xs text-slate-500">
                  {room.tenantName || <span className="italic text-slate-400">ว่าง</span>}
                </div>
              </div>

              {/* Rent Input */}
              <div className="mb-1 @2xl:mb-0">
                <div className="mb-0.5 text-[10px] text-slate-500 @2xl:hidden">
                  ค่าเช่า
                </div>
                <InputNumber
                  min={0}
                  value={effectiveRent(room, m)}
                  onChange={(v) => updateMeter(room.id, 'roomPrice', v ?? 0)}
                  className="!w-full"
                  size="small"
                />
              </div>

              {/* Water before + after — paired on mobile so the two
                  readings sit on the same line. `@2xl:contents` makes the
                  wrapper transparent in CSS grid mode (desktop) so the
                  parent's 8-col layout still drives positioning there. */}
              <div className="mb-1 grid grid-cols-2 gap-2 @2xl:mb-0 @2xl:contents">
                <div>
                  <div className="mb-0.5 text-[10px] text-slate-500 @2xl:hidden">
                    <ExperimentOutlined className="text-sky-500" /> น้ำ ก่อน
                  </div>
                  <InputNumber
                    min={0}
                    value={m.waterBefore}
                    onChange={(v) => updateMeter(room.id, 'waterBefore', v ?? 0)}
                    className="!w-full"
                    size="small"
                  />
                </div>
                <div>
                  <div className="mb-0.5 text-[10px] text-slate-500 @2xl:hidden">
                    <ExperimentOutlined className="text-sky-500" /> น้ำ หลัง
                  </div>
                  <InputNumber
                    min={0}
                    value={m.waterAfter}
                    onChange={(v) => updateMeter(room.id, 'waterAfter', v ?? 0)}
                    className="!w-full"
                    size="small"
                  />
                </div>
              </div>

              {/* Electric before + after — same pairing pattern. */}
              <div className="mb-1 grid grid-cols-2 gap-2 @2xl:mb-0 @2xl:contents">
                <div>
                  <div className="mb-0.5 text-[10px] text-slate-500 @2xl:hidden">
                    <ThunderboltOutlined className="text-amber-500" /> ไฟ ก่อน
                  </div>
                  <InputNumber
                    min={0}
                    value={m.electricBefore}
                    onChange={(v) => updateMeter(room.id, 'electricBefore', v ?? 0)}
                    className="!w-full"
                    size="small"
                  />
                </div>
                <div>
                  <div className="mb-0.5 text-[10px] text-slate-500 @2xl:hidden">
                    <ThunderboltOutlined className="text-amber-500" /> ไฟ หลัง
                  </div>
                  <InputNumber
                    min={0}
                    value={m.electricAfter}
                    onChange={(v) => updateMeter(room.id, 'electricAfter', v ?? 0)}
                    className="!w-full"
                    size="small"
                  />
                </div>
              </div>

              {/* Total + Generate. Phone: one footer line — the total is the
                  row's headline (bigger, first) with the actions beside it as
                  real touch targets; desktop: stacked in the last column. */}
              <div className="mt-3 flex items-center justify-between border-t border-slate-100 pt-2 @2xl:mt-0 @2xl:flex-col @2xl:items-end @2xl:justify-center @2xl:gap-1 @2xl:border-0 @2xl:pt-0">
                <div className="flex flex-col items-start @2xl:items-end">
                  <Text strong className="text-base text-[#1e5a8a] @2xl:text-sm">{thb.format(total)}</Text>
                  <Popover
                    trigger="click"
                    placement="left"
                    title={`ค่าใช้จ่ายเพิ่ม — ห้อง ${room.number}`}
                    content={
                      <div className="w-72 space-y-2">
                        {(m.customFees ?? []).map((f) => (
                          <div key={f.id} className="flex items-center gap-1">
                            <Input
                              size="small"
                              placeholder="เช่น ค่าซ่อมประตู"
                              value={f.label}
                              onChange={(e) => updateFee(room.id, f.id, { label: e.target.value })}
                            />
                            <InputNumber
                              size="small"
                              placeholder="บาท"
                              value={f.amount}
                              onChange={(v) => updateFee(room.id, f.id, { amount: v ?? 0 })}
                              className="!w-24"
                            />
                            <Button
                              size="small"
                              type="text"
                              danger
                              icon={<DeleteOutlined />}
                              onClick={() => removeFee(room.id, f.id)}
                            />
                          </div>
                        ))}
                        <Button size="small" type="dashed" block icon={<PlusOutlined />} onClick={() => addFee(room.id)}>
                          เพิ่มรายการ
                        </Button>
                        <div className="text-[11px] leading-snug text-slate-400">
                          คิดเฉพาะรายการที่มีชื่อและจำนวนเงิน · ใส่จำนวนติดลบเพื่อเป็นส่วนลด
                        </div>
                      </div>
                    }
                  >
                    <Button
                      size="small"
                      type="link"
                      icon={<PlusOutlined />}
                      className={`!h-auto !p-0 !text-[11px] ${effectiveFees(m).length > 0 ? '!text-amber-600' : '!text-slate-400'}`}
                    >
                      {effectiveFees(m).length > 0
                        ? `ค่าอื่นๆ ${effectiveFees(m).length} รายการ`
                        : 'ค่าอื่นๆ'}
                    </Button>
                  </Popover>
                </div>
                <div className="flex gap-1 @2xl:gap-2">
                  <Button
                    type="link"
                    size="small"
                    icon={<EyeOutlined />}
                    loading={generating === room.id}
                    disabled={outOfCredits && !isFreeToRegen(room.id)}
                    onClick={async () => {
                      if (!(await confirmRoomCharge(room))) return
                      const res = await handleGenerate(room, true)
                      if (res.insufficient) return notifyOutOfCredits()
                      if (res.charged) refreshBalance()
                      if (res.bill) setPreviewBill(res.bill)
                    }}
                    className="!h-9 !w-9 !text-base @2xl:!h-auto @2xl:!w-auto @2xl:!px-0 @2xl:!text-xs"
                    title="ดูตัวอย่าง"
                    aria-label="ดูตัวอย่าง"
                  />
                  <Button
                    type="link"
                    size="small"
                    icon={<PrinterOutlined />}
                    loading={generating === room.id}
                    disabled={outOfCredits && !isFreeToRegen(room.id)}
                    onClick={async () => {
                      if (!(await confirmRoomCharge(room))) return
                      const res = await handleGenerate(room)
                      if (res.insufficient) return notifyOutOfCredits()
                      if (res.charged) refreshBalance()
                      if (res.bill) onGenerated([res.bill])
                    }}
                    className="!h-9 !w-9 !text-base @2xl:!h-auto @2xl:!w-auto @2xl:!px-0 @2xl:!text-xs"
                    title="พิมพ์"
                    aria-label="พิมพ์"
                  />
                </div>
              </div>
            </div>
          )
        })}
      </div>

      {/* Bottom action bar. Sticky so the primary action is always a thumb
          away — but on a phone it must stay a thin strip, not a card that
          swallows a fifth of the screen and hides the rows underneath. */}
      <div
        className="sticky bottom-0 z-10 -mx-3 border-t border-sky-200 bg-white/95 px-3 py-2 shadow-[0_-4px_16px_rgba(15,23,42,.08)] backdrop-blur @2xl:mx-0 @2xl:rounded-xl @2xl:border @2xl:p-4 @2xl:shadow-lg"
        style={{ paddingBottom: 'max(0.5rem, env(safe-area-inset-bottom))' }}
      >
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 @2xl:hidden">
          <span className="text-xs font-medium text-sky-800">เลือก {selected.size}/{roomList.length} ห้อง</span>
          {notEnoughCredits ? (
            <span className="text-[11px] text-rose-600">เครดิตไม่พอ (ต้องใช้ {chargeableSelected.toLocaleString('th-TH')})</span>
          ) : chargeableSelected > 0 ? (
            <span className="text-[11px] text-slate-500">หัก {chargeableSelected.toLocaleString('th-TH')} เครดิต · เหลือ {afterBalance.toLocaleString('th-TH')}</span>
          ) : generatedRooms.size > 0 ? (
            <span className="text-[11px] text-emerald-700"><CheckCircleOutlined /> สร้างแล้ว {generatedRooms.size} ห้อง</span>
          ) : null}
        </div>
        <div className="mt-1.5 grid grid-cols-[auto_1fr] gap-2 @2xl:hidden">
          <Button
            icon={<SaveOutlined />}
            onClick={() => void handleSaveMeters()}
            disabled={selected.size === 0 || generating !== null}
            loading={savingMeters}
            aria-label="บันทึกค่ามิเตอร์"
          >
            บันทึก
          </Button>
          <Button
            type="primary"
            icon={<PrinterOutlined />}
            onClick={handleGenerateSelected}
            disabled={selected.size === 0 || notEnoughCredits || savingMeters}
            loading={generating !== null}
            block
          >
            สร้างบิล {selected.size} ห้อง
          </Button>
        </div>

        <div className="hidden @2xl:block">
        <Row gutter={[12, 12]} align="middle">
          <Col xs={24} sm={12}>
            <div className="flex items-center gap-3">
              <Tag color="blue" className="!text-sm">
                เลือก {selected.size}/{roomList.length} ห้อง
              </Tag>
              {generatedRooms.size > 0 && (
                <Tag color="green" className="!text-sm">
                  <CheckCircleOutlined /> สร้างแล้ว {generatedRooms.size} ห้อง
                </Tag>
              )}
            </div>
          </Col>
          <Col xs={24} sm={12} className="sm:text-right">
            {notEnoughCredits && (
              <div className="mb-1.5 text-xs text-rose-600">
                ต้องใช้ {chargeableSelected.toLocaleString('th-TH')} เครดิต · มี{' '}
                {credits.toLocaleString('th-TH')} — เติมเครดิตหรือเลือกห้องน้อยลง
              </div>
            )}
            {!notEnoughCredits && chargeableSelected > 0 && (
              <div className="mb-1.5 text-xs text-slate-500">
                จะหัก {chargeableSelected.toLocaleString('th-TH')} เครดิต · คงเหลือหลังหัก{' '}
                {afterBalance.toLocaleString('th-TH')}
              </div>
            )}
            <Space wrap className="justify-end">
              <Button
                size="large"
                icon={<SaveOutlined />}
                onClick={() => void handleSaveMeters()}
                disabled={selected.size === 0 || generating !== null}
                loading={savingMeters}
              >
                บันทึกค่ามิเตอร์
              </Button>
              <Button
                type="primary"
                size="large"
                icon={<PrinterOutlined />}
                onClick={handleGenerateSelected}
                disabled={selected.size === 0 || notEnoughCredits || savingMeters}
                loading={generating !== null}
              >
                สร้างบิลที่เลือก ({selected.size} ห้อง)
              </Button>
            </Space>
          </Col>
        </Row>
        </div>
      </div>
      {/* Preview Modal */}
      <Modal
        open={previewBill !== null}
        footer={null}
        onCancel={() => setPreviewBill(null)}
        width="100%"
        className="!m-0 !max-w-full !p-0"
        styles={{ body: { padding: 0, minHeight: '100vh', backgroundColor: '#f1f5f9' } }}
        destroyOnClose
        closeIcon={null}
      >
        {previewBill && (
          <BillPrintView
            bills={[previewBill]}
            onBack={() => setPreviewBill(null)}
            creditPerBill={tpl?.slipVerifyEnabled ? rates.lineSendVerifiedCharge : rates.lineSendCharge}
            onCreditsChanged={refreshBalance}
          />
        )}
      </Modal>
    </div>
  )
}
