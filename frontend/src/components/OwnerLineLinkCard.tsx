import { CrownTwoTone, ReloadOutlined } from '@ant-design/icons'
import { App as AntApp, Button, Modal, Typography } from 'antd'
import { useState } from 'react'

import { lineLinkCodesApi, type RoomLineLinkCode } from '../lib/lineSettings'

const { Paragraph, Text } = Typography

type Props = {
  apartmentId: string
  /** Asks the parent to re-read LINE settings, so the banner disappears once
   *  the owner has actually sent the code to the bot. */
  onRefresh?: () => void
}

/**
 * Prompt shown ONLY while the apartment has no owner LINE account linked.
 *
 * Replaces the old per-row "ตั้งเป็นเจ้าของ" button in the LINE-users table.
 * That approach had two problems: it only worked once the owner had already
 * messaged the bot (so the account existed to pick), and it asked the owner to
 * recognise their own opaque `U0680b3c…` id among every tenant's. Sending a code
 * from their own phone proves control of that account directly — the same proof
 * the tenant room-link flow already relies on.
 */
export function OwnerLineLinkCard({ apartmentId, onRefresh }: Props) {
  const { message } = AntApp.useApp()
  const [open, setOpen] = useState(false)
  const [code, setCode] = useState<RoomLineLinkCode | null>(null)
  const [loading, setLoading] = useState(false)

  async function load(force = false) {
    setLoading(true)
    try {
      const c = await lineLinkCodesApi.generateOwner(apartmentId, force)
      setCode(c)
      if (force) void message.success('สร้างรหัสใหม่แล้ว')
      onRefresh?.()
    } catch (err: any) {
      void message.error(err?.message ?? 'สร้างรหัสไม่สำเร็จ')
    } finally {
      setLoading(false)
    }
  }

  function openDialog() {
    setOpen(true)
    if (!code) void load(false)
  }

  return (
    <>
      <div className="mb-4 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0">
            <div className="flex items-center gap-2 font-medium text-amber-900">
              <CrownTwoTone twoToneColor="#f59e0b" />
              ยังไม่ได้เชื่อม LINE ของเจ้าของหอ
            </div>
            <div className="mt-0.5 text-sm text-amber-800">
              เชื่อมแล้วจะได้รับแจ้งเตือนฝั่งเจ้าของทาง LINE เช่น สลิปที่รอตรวจสอบ และคำขอจากผู้เช่า
            </div>
          </div>
          <Button type="primary" onClick={openDialog}>
            เชื่อม LINE เจ้าของหอ
          </Button>
        </div>
      </div>

      <Modal
        open={open}
        onCancel={() => {
          setOpen(false)
          onRefresh?.()
        }}
        title="เชื่อม LINE ของเจ้าของหอ"
        footer={[
          <Button key="rotate" icon={<ReloadOutlined />} loading={loading} onClick={() => load(true)}>
            สร้างรหัสใหม่
          </Button>,
          <Button
            key="close"
            type="primary"
            onClick={() => {
              setOpen(false)
              onRefresh?.()
            }}
          >
            ปิด
          </Button>,
        ]}
      >
        <Paragraph className="!mb-3">
          เปิด LINE ที่ <Text strong>เพิ่มเพื่อนกับบอทของหอนี้แล้ว</Text> แล้วพิมพ์รหัสด้านล่างส่งไปในแชท
        </Paragraph>

        <div className="rounded-xl border border-dashed border-slate-300 bg-slate-50 py-5 text-center">
          {code ? (
            <div className="font-display tnum text-4xl font-bold tracking-[0.2em] text-[#1e5a8a]">
              {code.code}
            </div>
          ) : (
            <div className="text-slate-400">กำลังสร้างรหัส…</div>
          )}
        </div>

        <Paragraph className="!mb-0 !mt-3">
          <Text type="secondary" className="text-xs">
            บัญชี LINE ที่ส่งรหัสนี้จะกลายเป็นเจ้าของหอ — ส่งจากเครื่องของคุณเองเท่านั้น
            รหัสใช้ได้ครั้งเดียว หากส่งผิดเครื่องให้กด “สร้างรหัสใหม่”
          </Text>
        </Paragraph>
      </Modal>
    </>
  )
}
