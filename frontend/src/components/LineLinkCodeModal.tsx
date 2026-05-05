import { CopyOutlined, ReloadOutlined } from '@ant-design/icons'
import {
  Alert,
  App as AntApp,
  Button,
  Modal,
  Skeleton,
  Space,
  Typography,
} from 'antd'
import dayjs from 'dayjs'
import { useEffect, useState } from 'react'
import {
  lineLinkCodesApi,
  lineSettingsApi,
  type LineSettings,
  type RoomLineLinkCode,
} from '../lib/lineSettings'
import { type Room } from '../lib/rooms'

const { Text, Paragraph } = Typography

type Props = {
  open: boolean
  apartmentId: string
  room: Room | null
  onClose: () => void
}

export function LineLinkCodeModal({ open, apartmentId, room, onClose }: Props) {
  const { message } = AntApp.useApp()

  const [settings, setSettings] = useState<LineSettings | null>(null)
  const [code, setCode] = useState<RoomLineLinkCode | null>(null)
  const [loading, setLoading] = useState(false)
  const [rotating, setRotating] = useState(false)

  useEffect(() => {
    if (!open || !room || !apartmentId) return
    let alive = true
    setLoading(true)
    setCode(null)
    Promise.all([
      lineSettingsApi.fetch(apartmentId),
      lineLinkCodesApi.generate(apartmentId, room.id, false),
    ])
      .then(([s, c]) => {
        if (!alive) return
        setSettings(s)
        setCode(c)
      })
      .catch((err: any) => {
        if (alive) void message.error(err?.message ?? 'สร้างรหัสไม่สำเร็จ')
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [open, room, apartmentId, message])

  async function handleRotate() {
    if (!room) return
    setRotating(true)
    try {
      const fresh = await lineLinkCodesApi.generate(apartmentId, room.id, true)
      setCode(fresh)
      void message.success('สร้างรหัสใหม่แล้ว')
    } catch (err: any) {
      void message.error(err?.message ?? 'สร้างรหัสไม่สำเร็จ')
    } finally {
      setRotating(false)
    }
  }

  function copy(value: string, label: string) {
    void navigator.clipboard.writeText(value).then(
      () => message.success(`คัดลอก${label}แล้ว`),
      () => message.error('คัดลอกไม่สำเร็จ'),
    )
  }

  const friendUrl = settings?.friendUrl ?? ''
  const officialId = settings?.lineOfficialId || settings?.basicId || '@<your-line-id>'
  const tenantName = room?.tenantName?.trim() || 'ผู้เช่า'

  const shareText = code
    ? `สวัสดีคุณ ${tenantName} 🏠\n\n` +
      `กรุณาเพิ่มเพื่อน LINE: ${officialId}\n` +
      (friendUrl ? `${friendUrl}\n\n` : '\n') +
      `แล้วพิมพ์รหัสนี้ในแชท: ${code.code}\n` +
      `(รหัสหมดอายุ: ${dayjs(code.expiresAt).format('DD/MM/YYYY HH:mm')})`
    : ''

  return (
    <Modal
      open={open}
      onCancel={onClose}
      title={<span className="text-[#06c755]">🔗 เชื่อม LINE · ห้อง {room?.number ?? ''}</span>}
      footer={[
        <Button key="rotate" icon={<ReloadOutlined />} onClick={handleRotate} loading={rotating} disabled={!code}>
          สร้างรหัสใหม่
        </Button>,
        <Button key="close" onClick={onClose}>
          ปิด
        </Button>,
      ]}
      width={520}
    >
      {loading || !code || !settings ? (
        <Skeleton active paragraph={{ rows: 4 }} />
      ) : !settings.hasAccessToken ? (
        <Alert
          type="warning"
          showIcon
          message="ยังไม่ได้ตั้งค่า LINE Channel ของหอพักนี้"
          description={
            <span>
              กรุณาตั้งค่า Channel Access Token + Channel Secret ที่หน้า{' '}
              <a href={`/apartments/${apartmentId}/line-settings`}>ตั้งค่า LINE</a> ก่อนสร้างรหัสเชื่อม
            </span>
          }
        />
      ) : (
        <div className="space-y-4">
          <div className="flex flex-col items-center rounded-lg border border-emerald-200 bg-emerald-50/40 p-4">
            <Text type="secondary" className="text-xs">รหัสเชื่อม 6 หลัก</Text>
            <div className="my-2 font-mono text-[44px] font-bold tracking-[0.4em] text-emerald-700">
              {code.code}
            </div>
            <Text type="secondary" className="text-xs">
              หมดอายุ: {dayjs(code.expiresAt).format('DD/MM/YYYY HH:mm')}
            </Text>
          </div>

          <Alert
            type="info"
            showIcon
            message="วิธีใช้"
            description={
              <ol className="ml-4 list-decimal text-sm">
                <li>ส่งข้อความด้านล่างให้ผู้เช่า (LINE / SMS / กระดาษ ก็ได้)</li>
                <li>ผู้เช่าเพิ่มเพื่อนกับ LINE Official Account ของหอ</li>
                <li>ผู้เช่าพิมพ์รหัส 6 หลักในแชท</li>
                <li>ระบบจะตอบกลับ "เชื่อมโยงสำเร็จ" และส่งบิลให้ผู้เช่าทาง LINE ต่อจากนี้</li>
              </ol>
            }
          />

          <div>
            <div className="mb-1 flex items-center justify-between">
              <Text strong className="text-sm">ข้อความที่จะส่งให้ผู้เช่า</Text>
              <Button size="small" icon={<CopyOutlined />} onClick={() => copy(shareText, 'ข้อความ')}>
                คัดลอก
              </Button>
            </div>
            <Paragraph className="!mb-0 whitespace-pre-line rounded bg-slate-50 p-3 text-sm">
              {shareText}
            </Paragraph>
          </div>

          {friendUrl && (
            <Space size="small" wrap>
              <Text type="secondary" className="text-xs">ลิงก์เพิ่มเพื่อน:</Text>
              <a href={friendUrl} target="_blank" rel="noreferrer" className="text-sm">{friendUrl}</a>
              <Button size="small" icon={<CopyOutlined />} onClick={() => copy(friendUrl, 'ลิงก์')}>
                คัดลอก
              </Button>
            </Space>
          )}
        </div>
      )}
    </Modal>
  )
}
