// Per-apartment LINE channel settings + linked LINE users + link codes.

import { api } from './api'

// ─── Settings ───────────────────────────────────────────────────────────────

// What the API echoes back. Tokens are masked server-side; the `has*` flags
// let the UI render "ตั้งค่าแล้ว" without ever holding the real secret.
export type LineSettings = {
  id?: string
  apartmentId: string
  channelAccessTokenMasked: string
  channelSecretMasked: string
  hasAccessToken: boolean
  hasChannelSecret: boolean
  lineOfficialId: string
  basicId: string
  friendUrl: string
  webhookUrl: string
  enabled: boolean
  /** Opt-in for the Gemini-powered LINE AI assistant. Off by default. */
  aiEnabled: boolean
  /** LINE userId of the apartment owner. When set, the system pushes a
   *  notification here for tenant-initiated events that need attention. */
  ownerLineUserId?: string
  webhookSetUpAt?: string
  updatedAt?: string
  /** Owner-customisable bill messages. Empty string means "use default". */
  messageMonthlyBill: string
  messageMoveInBill: string
  /** Server-provided defaults for the editor's "Reset" button. */
  defaultMessageMonthlyBill: string
  defaultMessageMoveInBill: string
}

// `nil` (key omitted) = no change. Empty string = clear (server falls back
// to the canonical default at send time).
export type UpsertLineSettingsInput = {
  channelAccessToken?: string
  channelSecret?: string
  lineOfficialId?: string
  basicId?: string
  enabled?: boolean
  aiEnabled?: boolean
  /** Empty string clears the owner; nil/omitted means no change. */
  ownerLineUserId?: string
  messageMonthlyBill?: string
  messageMoveInBill?: string
}

export type LineBotInfo = {
  userId: string
  basicId: string
  premiumId: string
  displayName: string
  pictureUrl: string
  chatMode: string
  markAsReadMode: string
}

export const lineSettingsApi = {
  async fetch(apartmentId: string): Promise<LineSettings> {
    const res = await api<{ settings: LineSettings }>(
      `/apartments/${apartmentId}/line-settings`,
    )
    return res.settings
  },
  async save(apartmentId: string, input: UpsertLineSettingsInput): Promise<LineSettings> {
    const res = await api<{ settings: LineSettings }>(
      `/apartments/${apartmentId}/line-settings`,
      { method: 'PUT', body: JSON.stringify(input) },
    )
    return res.settings
  },
  async test(apartmentId: string): Promise<LineBotInfo> {
    const res = await api<{ ok: boolean; info: LineBotInfo }>(
      `/apartments/${apartmentId}/line-settings/test`,
      { method: 'POST', body: '{}' },
    )
    return res.info
  },
}

// ─── Linked LINE users ──────────────────────────────────────────────────────

export type LineUser = {
  id: string
  ownerId: string
  apartmentId: string
  lineUserId: string
  displayName: string
  pictureUrl: string
  roomId?: string
  linkedAt?: string
  followedAt: string
  unfollowedAt?: string
  lastInteractionAt: string
  /** ISO timestamp; AI is paused for this user until this time. Past or
   *  missing means AI is active. */
  aiPausedUntil?: string
  createdAt: string
  updatedAt: string
}

export const lineUsersApi = {
  async list(apartmentId: string): Promise<LineUser[]> {
    const res = await api<{ users: LineUser[] }>(
      `/apartments/${apartmentId}/line-users`,
    )
    return res.users ?? []
  },
  async unlink(apartmentId: string, lineUserRecordId: string): Promise<void> {
    await api<void>(
      `/apartments/${apartmentId}/line-users/${lineUserRecordId}/link`,
      { method: 'DELETE' },
    )
  },
  /** Pause AI replies for this user. Defaults to 4 hours; max 168 (7 days). */
  async pauseAI(apartmentId: string, lineUserRecordId: string, hours = 4): Promise<LineUser> {
    const res = await api<{ user: LineUser }>(
      `/apartments/${apartmentId}/line-users/${lineUserRecordId}/pause-ai`,
      { method: 'POST', body: JSON.stringify({ hours }) },
    )
    return res.user
  },
  /** Resume AI replies (clears the pause flag). */
  async resumeAI(apartmentId: string, lineUserRecordId: string): Promise<LineUser> {
    const res = await api<{ user: LineUser }>(
      `/apartments/${apartmentId}/line-users/${lineUserRecordId}/pause-ai`,
      { method: 'DELETE' },
    )
    return res.user
  },
}

// ─── Room link code ─────────────────────────────────────────────────────────

export type RoomLineLinkCode = {
  id?: string
  apartmentId: string
  /** 'room' binds the sender to a room; 'owner' binds them as the apartment
   *  owner. Absent on codes issued before owner-linking existed — treat a
   *  missing value as 'room'. */
  kind?: 'room' | 'owner'
  /** Absent on an owner code — it binds no room. */
  roomId?: string
  roomNumber?: string
  code: string
  expiresAt: string
  createdAt?: string
}

export const lineLinkCodesApi = {
  /** Reuse the active code if any; pass `force=true` to rotate. */
  async generate(
    apartmentId: string,
    roomId: string,
    force = false,
  ): Promise<RoomLineLinkCode> {
    const qs = force ? '?force=1' : ''
    const res = await api<{ code: RoomLineLinkCode }>(
      `/apartments/${apartmentId}/rooms/${roomId}/line-link-code${qs}`,
      { method: 'POST', body: '{}' },
    )
    return res.code
  },
  /** The apartment's OWNER link code — the owner sends it to the bot from
   *  their own phone to bind that LINE account as the owner's. Reuses the
   *  active code; `force=true` rotates it. */
  async generateOwner(apartmentId: string, force = false): Promise<RoomLineLinkCode> {
    const qs = force ? '?force=1' : ''
    const res = await api<{ code: RoomLineLinkCode }>(
      `/apartments/${apartmentId}/owner-line-link-code${qs}`,
      { method: 'POST', body: '{}' },
    )
    return res.code
  },
}

// ─── Send bill to LINE ──────────────────────────────────────────────────────

export type SendBillInput = {
  /** Owner-edited message text (already substituted). Empty = use saved template. */
  customMessage?: string
  /** PNG data URL produced by html2canvas. Optional. */
  imageDataUrl?: string
  /** PDF data URL produced by jsPDF. Optional. */
  pdfDataUrl?: string
}

export type SendBillResult = {
  sentTo: string
  hasImage: boolean
  hasPDF: boolean
  /** Whether a credit was actually deducted for this send (false on a free
   *  resend of an already-sent bill). */
  creditCharged?: boolean
  /** Credits this send costs (1, or 2 when slip auto-verify is enabled). */
  creditAmount?: number
}

export const lineSendApi = {
  async sendMonthlyBill(billId: string, input: SendBillInput = {}): Promise<SendBillResult> {
    return api<SendBillResult>(`/bills/${billId}/send-line`, {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },
  async sendMoveInBill(billId: string, input: SendBillInput = {}): Promise<SendBillResult> {
    return api<SendBillResult>(`/move-in-bills/${billId}/send-line`, {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },
  /** Recipient comes from the LINE identity snapshotted on the bill — the
   *  room's link is already swept by the time a move-out bill exists. */
  async sendMoveOutBill(billId: string, input: SendBillInput = {}): Promise<SendBillResult> {
    return api<SendBillResult>(`/move-out-bills/${billId}/send-line`, {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },
  async broadcast(apartmentId: string, text: string): Promise<{ sent: number; failed: number }> {
    return api<{ sent: number; failed: number }>(
      `/apartments/${apartmentId}/line-broadcast`,
      { method: 'POST', body: JSON.stringify({ text }) },
    )
  },
}

// ─── Public bill view (signed token) ────────────────────────────────────────

import { type Bill } from './billTemplate'
import { type MoveInBill } from './moveInTemplate'
import { type MoveOutBill } from './moveOutBills'

export type PublicBillResponse =
  | { kind: 'monthly'; bill: Bill }
  | { kind: 'moveIn'; bill: MoveInBill }
  | { kind: 'moveOut'; bill: MoveOutBill }

export const publicBillApi = {
  async fetch(token: string): Promise<PublicBillResponse> {
    return api<PublicBillResponse>(`/public/bills/${token}`)
  },
}
