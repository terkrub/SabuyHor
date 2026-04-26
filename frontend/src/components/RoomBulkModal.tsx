import { DeleteOutlined, PlusOutlined, ThunderboltOutlined } from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Card,
  Col,
  Divider,
  Input,
  InputNumber,
  Modal,
  Row,
  Space,
  Tag,
  Typography,
} from 'antd'
import { useMemo, useState } from 'react'
import {
  rooms,
  expandBlocks,
  type BulkCreateRoomsResult,
  type RoomNumberBlock,
} from '../lib/rooms'

const { Text, Paragraph } = Typography

type Props = {
  open: boolean
  apartmentId: string
  onClose: () => void
  onCreated: (result: BulkCreateRoomsResult) => void
}

const defaultBlock = (): RoomNumberBlock => ({
  prefix: '',
  start: 1,
  end: 10,
  padWidth: 0,
})

export function RoomBulkModal({ open, apartmentId, onClose, onCreated }: Props) {
  const { message } = AntApp.useApp()
  const [blocks, setBlocks] = useState<RoomNumberBlock[]>([
    { prefix: '1', start: 1, end: 10, padWidth: 2 },
  ])
  const [saving, setSaving] = useState(false)

  const preview = useMemo(() => expandBlocks(blocks), [blocks])

  function updateBlock(idx: number, patch: Partial<RoomNumberBlock>) {
    setBlocks((prev) => prev.map((b, i) => (i === idx ? { ...b, ...patch } : b)))
  }

  async function handleSubmit() {
    if (preview.length === 0) {
      void message.warning('ยังไม่มีหมายเลขห้องที่จะสร้าง')
      return
    }
    if (preview.length > 500) {
      void message.warning('สร้างได้ครั้งละไม่เกิน 500 ห้อง')
      return
    }
    try {
      setSaving(true)
      const result = await rooms.bulkCreate(apartmentId, { blocks })
      onCreated(result)
      reset()
      onClose()
    } catch (err) {
      const apiErr = err as { message?: string }
      void message.error(apiErr.message ?? 'สร้างห้องไม่สำเร็จ')
    } finally {
      setSaving(false)
    }
  }

  function reset() {
    setBlocks([{ prefix: '1', start: 1, end: 10, padWidth: 2 }])
  }

  return (
    <Modal
      open={open}
      title={
        <Space>
          <ThunderboltOutlined className="text-[#1e5a8a]" />
          <span>สร้างห้องหลายห้องพร้อมกัน</span>
        </Space>
      }
      onCancel={() => {
        if (!saving) onClose()
      }}
      onOk={handleSubmit}
      okText={`สร้าง ${preview.length} ห้อง`}
      cancelText="ยกเลิก"
      okButtonProps={{ disabled: preview.length === 0 }}
      confirmLoading={saving}
      width={720}
      destroyOnClose
    >
      <Paragraph className="!mb-4 text-slate-600">
        กำหนดรูปแบบหมายเลขห้องของแต่ละชั้น/อาคาร ระบบจะสร้างหมายเลขห้องให้อัตโนมัติ
      </Paragraph>

      <div className="space-y-3">
        {blocks.map((b, idx) => {
          const expanded = expandBlocks([b])
          return (
            <Card
              key={idx}
              size="small"
              className="border-slate-200 bg-slate-50/60"
              title={
                <Space>
                  <Text strong>บล็อกที่ {idx + 1}</Text>
                  <Tag color="blue">{expanded.length} ห้อง</Tag>
                </Space>
              }
              extra={
                blocks.length > 1 ? (
                  <Button
                    type="text"
                    size="small"
                    danger
                    icon={<DeleteOutlined />}
                    onClick={() =>
                      setBlocks((prev) => prev.filter((_, i) => i !== idx))
                    }
                  />
                ) : null
              }
            >
              <Row gutter={12} className="!mb-2">
                <Col xs={12} sm={6}>
                  <div className="mb-1 text-xs text-slate-500">คำนำหน้า</div>
                  <Input
                    placeholder="เช่น 1, A, B01-"
                    value={b.prefix}
                    onChange={(e) => updateBlock(idx, { prefix: e.target.value })}
                    maxLength={6}
                  />
                </Col>
                <Col xs={12} sm={6}>
                  <div className="mb-1 text-xs text-slate-500">เริ่มที่</div>
                  <InputNumber
                    value={b.start}
                    onChange={(v) => updateBlock(idx, { start: Number(v) || 0 })}
                    min={0}
                    className="!w-full"
                  />
                </Col>
                <Col xs={12} sm={6}>
                  <div className="mb-1 text-xs text-slate-500">ถึง</div>
                  <InputNumber
                    value={b.end}
                    onChange={(v) => updateBlock(idx, { end: Number(v) || 0 })}
                    min={0}
                    className="!w-full"
                  />
                </Col>
                <Col xs={12} sm={6}>
                  <div className="mb-1 text-xs text-slate-500">ความยาวเลข (เติม 0)</div>
                  <InputNumber
                    value={b.padWidth}
                    onChange={(v) =>
                      updateBlock(idx, { padWidth: Math.min(Math.max(Number(v) || 0, 0), 6) })
                    }
                    min={0}
                    max={6}
                    className="!w-full"
                  />
                </Col>
              </Row>
              <div className="rounded bg-white px-2 py-1 text-xs text-slate-600">
                ตัวอย่าง:{' '}
                <span className="font-mono">
                  {expanded.slice(0, 6).join(', ')}
                  {expanded.length > 6 ? `, … , ${expanded[expanded.length - 1]}` : ''}
                </span>
              </div>
            </Card>
          )
        })}
        <Button
          block
          icon={<PlusOutlined />}
          onClick={() =>
            setBlocks((prev) => [
              ...prev,
              // Inherit padWidth from the first block so all floors/buildings
              // use the same zero-padding by default (users almost always
              // want 101-110, 201-210 with matching widths).
              { ...defaultBlock(), padWidth: prev[0]?.padWidth ?? 0 },
            ])
          }
        >
          เพิ่มบล็อก (เช่น อีกชั้น/อาคาร)
        </Button>
      </div>

      <Divider className="!my-4" />

      <div className="rounded-lg border border-slate-200 bg-slate-50 p-3">
        <div className="mb-2 flex items-center justify-between">
          <Text strong>สรุปรายการ</Text>
          <Tag color={preview.length > 0 ? 'green' : 'default'}>
            {preview.length} ห้อง
          </Tag>
        </div>
        {preview.length === 0 ? (
          <Text type="secondary">ยังไม่มีหมายเลขห้อง</Text>
        ) : (
          <div className="max-h-32 overflow-auto font-mono text-xs text-slate-700">
            {preview.join(', ')}
          </div>
        )}
        {preview.length > 500 ? (
          <Text type="danger" className="!mt-2 block">
            เกินจำนวนสูงสุด 500 ห้องต่อครั้ง
          </Text>
        ) : null}
      </div>
    </Modal>
  )
}
