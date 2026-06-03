import {
  ArrowLeftOutlined,
  CheckCircleFilled,
  CloseCircleFilled,
  ExclamationCircleFilled,
  InboxOutlined,
  ReloadOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons'
import {
  Alert,
  App as AntApp,
  Breadcrumb,
  Button,
  Card,
  Col,
  Descriptions,
  Empty,
  Grid,
  Image,
  Row,
  Select,
  Space,
  Spin,
  Statistic,
  Tag,
  Typography,
  Upload,
} from 'antd'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { apartments, type Apartment } from '../lib/apartments'
import { rooms as roomsApi, type Room } from '../lib/rooms'
import {
  slipTestApi,
  type SlipDryRunResult,
  type SlipParty,
} from '../lib/slipTest'

const { Title, Paragraph, Text } = Typography
const { Dragger } = Upload

/** UX-level outcome derived from the backend result. Drives the colour
 *  of the status banner so the owner sees pass/fail at a glance. */
type Outcome = 'paid' | 'unmatched' | 'wrong_receiver' | 'easyslip_failed' | 'no_qr'

function deriveOutcome(r: SlipDryRunResult | null): Outcome | null {
  if (!r) return null
  if (!r.qrFound) return 'no_qr'
  if (!r.easySlipOk) return 'easyslip_failed'
  if (r.receiverVerification.configured && !r.receiverVerification.valid) return 'wrong_receiver'
  if (r.billMatch.roomChecked && r.billMatch.strategy === 'none') return 'unmatched'
  if (r.billMatch.matchedBills.length > 0) return 'paid'
  return 'unmatched'
}

const OUTCOME_META: Record<
  Outcome,
  { color: string; bg: string; icon: React.ReactNode; title: string; subtitle: string }
> = {
  paid: {
    color: '#16a34a',
    bg: '#dcfce7',
    icon: <CheckCircleFilled style={{ color: '#16a34a', fontSize: 28 }} />,
    title: 'ผ่านการตรวจสอบ และจับคู่บิลได้',
    subtitle: 'ในการใช้งานจริง ระบบจะมาร์คบิลเหล่านี้เป็นชำระแล้วโดยอัตโนมัติ',
  },
  unmatched: {
    color: '#d97706',
    bg: '#fef3c7',
    icon: <ExclamationCircleFilled style={{ color: '#d97706', fontSize: 28 }} />,
    title: 'ยืนยันสลิปได้ แต่ยอดไม่ตรงกับบิลค้างของห้องนี้',
    subtitle: 'เจ้าของหอจะต้องเข้ามาตรวจสอบและอัปเดตด้วยตนเอง',
  },
  wrong_receiver: {
    color: '#dc2626',
    bg: '#fee2e2',
    icon: <CloseCircleFilled style={{ color: '#dc2626', fontSize: 28 }} />,
    title: 'ผู้รับเงินไม่ตรงกับบัญชีของหอ',
    subtitle: 'สลิปนี้ถูกโอนให้บัญชีอื่น — ตรวจสอบและติดต่อผู้เช่า',
  },
  easyslip_failed: {
    color: '#dc2626',
    bg: '#fee2e2',
    icon: <CloseCircleFilled style={{ color: '#dc2626', fontSize: 28 }} />,
    title: 'EasySlip ตรวจสอบไม่ผ่าน',
    subtitle: 'อาจเป็นเพราะธนาคารยังไม่ได้บันทึก หรือสลิปไม่ถูกต้อง',
  },
  no_qr: {
    color: '#dc2626',
    bg: '#fee2e2',
    icon: <CloseCircleFilled style={{ color: '#dc2626', fontSize: 28 }} />,
    title: 'ไม่พบ QR Code ในรูปภาพ',
    subtitle: 'รูปอาจเบลอ มีแสงสะท้อน หรือถูกครอบตัดให้ QR หาย',
  },
}

export function SlipTestPage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message } = AntApp.useApp()
  const screens = Grid.useBreakpoint()
  const isMobile = screens.md === false

  const [apartment, setApartment] = useState<Apartment | null>(null)
  const [rooms, setRooms] = useState<Room[]>([])
  const [selectedRoomId, setSelectedRoomId] = useState<string | undefined>(undefined)

  const [imageDataUrl, setImageDataUrl] = useState<string | null>(null)
  const [previewName, setPreviewName] = useState<string>('')
  const [running, setRunning] = useState(false)
  const [result, setResult] = useState<SlipDryRunResult | null>(null)
  const [error, setError] = useState<string | null>(null)

  // Load apartment + rooms once.
  useEffect(() => {
    if (!apartmentId) return
    void (async () => {
      try {
        const [a, rs] = await Promise.all([
          apartments.get(apartmentId),
          roomsApi.list(apartmentId),
        ])
        setApartment(a)
        setRooms(rs)
      } catch (e) {
        message.error((e as Error).message)
      }
    })()
  }, [apartmentId, message])

  const outcome = useMemo(() => deriveOutcome(result), [result])

  const handleFile = useCallback(
    (file: File): boolean => {
      if (!file.type.startsWith('image/')) {
        message.error('กรุณาเลือกรูปภาพ (JPG หรือ PNG)')
        return false
      }
      const maxBytes = 8 * 1024 * 1024
      if (file.size > maxBytes) {
        message.error('ขนาดไฟล์ต้องไม่เกิน 8 MB')
        return false
      }
      const reader = new FileReader()
      reader.onload = () => {
        setImageDataUrl(reader.result as string)
        setPreviewName(file.name)
        setResult(null)
        setError(null)
      }
      reader.readAsDataURL(file)
      return false // prevent auto-upload
    },
    [message],
  )

  const handleReset = useCallback(() => {
    setImageDataUrl(null)
    setPreviewName('')
    setResult(null)
    setError(null)
  }, [])

  const handleRun = useCallback(async () => {
    if (!imageDataUrl) return
    setRunning(true)
    setError(null)
    setResult(null)
    try {
      const out = await slipTestApi.test(apartmentId, {
        imageDataUrl,
        roomId: selectedRoomId,
      })
      setResult(out)
    } catch (e) {
      const msg = (e as Error).message || 'ตรวจสอบไม่สำเร็จ'
      setError(msg)
    } finally {
      setRunning(false)
    }
  }, [apartmentId, imageDataUrl, selectedRoomId])

  return (
    <div style={{ minHeight: '100vh', background: '#f5f5f5', padding: isMobile ? 12 : 24 }}>
      <div style={{ maxWidth: 1200, margin: '0 auto' }}>
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          {/* Header */}
          <Space wrap>
            <Button icon={<ArrowLeftOutlined />} onClick={() => navigate(`/apartments`)}>
              กลับ
            </Button>
            <Breadcrumb
              items={[
                { title: <Link to="/apartments">หอพัก</Link> },
                { title: apartment?.name ?? '...' },
                { title: 'ทดสอบการตรวจสอบสลิป' },
              ]}
            />
          </Space>

          <div>
            <Title level={3} style={{ marginBottom: 4 }}>
              <ThunderboltOutlined style={{ color: '#1677ff', marginRight: 8 }} />
              ทดสอบการตรวจสอบสลิป
            </Title>
            <Paragraph type="secondary" style={{ marginBottom: 0 }}>
              อัปโหลดสลิปเพื่อดูว่าระบบจะตรวจสอบและจับคู่กับบิลของห้องไหน — นี่คือการ
              <Text strong> ทดสอบเท่านั้น </Text>
              ไม่บันทึกข้อมูล ไม่เปลี่ยนสถานะบิลใดๆ
            </Paragraph>
          </div>

          <Row gutter={[16, 16]}>
            {/* ─── Upload pane ────────────────────────────────────────────── */}
            <Col xs={24} lg={10}>
              <Card title="1. อัปโหลดสลิป" bordered={false} style={{ height: '100%' }}>
                <Space direction="vertical" size="middle" style={{ width: '100%' }}>
                  {!imageDataUrl ? (
                    <Dragger
                      multiple={false}
                      showUploadList={false}
                      accept="image/png,image/jpeg"
                      beforeUpload={handleFile}
                      style={{ background: '#fafafa' }}
                    >
                      <p className="ant-upload-drag-icon">
                        <InboxOutlined style={{ color: '#1677ff' }} />
                      </p>
                      <p className="ant-upload-text" style={{ fontWeight: 600 }}>
                        ลากรูปสลิปมาวางที่นี่
                      </p>
                      <p className="ant-upload-hint" style={{ color: '#888' }}>
                        หรือคลิกเพื่อเลือกไฟล์ — รองรับ JPG / PNG ขนาดไม่เกิน 8 MB
                      </p>
                    </Dragger>
                  ) : (
                    <div
                      style={{
                        border: '1px solid #e5e7eb',
                        borderRadius: 8,
                        padding: 12,
                        background: '#fff',
                      }}
                    >
                      <div style={{ display: 'flex', justifyContent: 'center', marginBottom: 8 }}>
                        <Image
                          src={imageDataUrl}
                          alt={previewName}
                          style={{ maxHeight: 320, borderRadius: 6 }}
                        />
                      </div>
                      <Space style={{ width: '100%', justifyContent: 'space-between' }} wrap>
                        <Text type="secondary" ellipsis style={{ maxWidth: 220 }}>
                          {previewName}
                        </Text>
                        <Button size="small" icon={<ReloadOutlined />} onClick={handleReset}>
                          เปลี่ยนรูป
                        </Button>
                      </Space>
                    </div>
                  )}

                  <div>
                    <Text strong style={{ display: 'block', marginBottom: 6 }}>
                      2. เลือกห้องที่ต้องการทดสอบจับคู่บิล (ไม่บังคับ)
                    </Text>
                    <Select
                      style={{ width: '100%' }}
                      allowClear
                      showSearch
                      placeholder="ไม่เลือก = ทดสอบเฉพาะการอ่านสลิป + ตรวจสอบบัญชีผู้รับ"
                      value={selectedRoomId}
                      onChange={(v) => setSelectedRoomId(v)}
                      optionFilterProp="label"
                      options={rooms.map((r) => ({
                        value: r.id,
                        label: `${r.number}${r.tenantName ? ` · ${r.tenantName}` : ''}`,
                      }))}
                    />
                  </div>

                  <Button
                    type="primary"
                    size="large"
                    block
                    icon={<ThunderboltOutlined />}
                    loading={running}
                    disabled={!imageDataUrl}
                    onClick={handleRun}
                  >
                    ทดสอบตรวจสอบสลิป
                  </Button>
                </Space>
              </Card>
            </Col>

            {/* ─── Result pane ────────────────────────────────────────────── */}
            <Col xs={24} lg={14}>
              <Card title="3. ผลการตรวจสอบ" bordered={false} style={{ minHeight: 400 }}>
                {error ? (
                  <Alert
                    type="error"
                    showIcon
                    message="ทดสอบไม่สำเร็จ"
                    description={error}
                  />
                ) : running ? (
                  <div
                    style={{
                      display: 'flex',
                      flexDirection: 'column',
                      alignItems: 'center',
                      justifyContent: 'center',
                      padding: '48px 0',
                      gap: 16,
                    }}
                  >
                    <Spin size="large" />
                    <Text type="secondary">กำลังตรวจสอบกับ EasySlip...</Text>
                  </div>
                ) : !result ? (
                  <Empty
                    image={Empty.PRESENTED_IMAGE_SIMPLE}
                    description={
                      <Text type="secondary">อัปโหลดสลิปและกดปุ่ม &quot;ทดสอบ&quot; เพื่อดูผล</Text>
                    }
                  />
                ) : (
                  <ResultView result={result} outcome={outcome} />
                )}
              </Card>
            </Col>
          </Row>
        </Space>
      </div>
    </div>
  )
}

// ─── Result view ──────────────────────────────────────────────────────────

function ResultView({
  result,
  outcome,
}: {
  result: SlipDryRunResult
  outcome: Outcome | null
}) {
  const meta = outcome ? OUTCOME_META[outcome] : null
  return (
    <Space direction="vertical" size="middle" style={{ width: '100%' }}>
      {/* Status banner */}
      {meta && (
        <div
          style={{
            background: meta.bg,
            borderRadius: 8,
            padding: 16,
            display: 'flex',
            gap: 12,
            alignItems: 'flex-start',
          }}
        >
          <div style={{ flexShrink: 0 }}>{meta.icon}</div>
          <div>
            <Text strong style={{ color: meta.color, fontSize: 16, display: 'block' }}>
              {meta.title}
            </Text>
            <Text type="secondary" style={{ display: 'block', marginTop: 2 }}>
              {meta.subtitle}
            </Text>
          </div>
        </div>
      )}

      {/* QR detection — only show details when something interesting */}
      <Section title="QR Code">
        {result.qrFound ? (
          <Space size={4}>
            <Tag color="green">พบ QR Code</Tag>
            <Text type="secondary" style={{ fontSize: 12 }}>
              ({result.qrPayload?.length ?? 0} ตัวอักษร)
            </Text>
          </Space>
        ) : (
          <Tag color="red">ไม่พบ QR</Tag>
        )}
      </Section>

      {/* EasySlip — only when QR found */}
      {result.qrFound && (
        <Section title="EasySlip">
          {result.easySlipOk ? (
            <Tag color="green">ตรวจสอบสำเร็จ</Tag>
          ) : (
            <Alert
              type="error"
              showIcon
              message={`รหัสจาก EasySlip: ${result.easySlipCode || 'unknown'}`}
              description={result.easySlipError}
            />
          )}
        </Section>
      )}

      {/* Amount + transaction details */}
      {result.easySlipOk && (
        <Section title="รายละเอียดธุรกรรม">
          <Row gutter={[16, 8]}>
            <Col xs={24} sm={12}>
              <Statistic
                title="ยอดเงิน"
                value={result.amount ?? 0}
                precision={2}
                suffix="บาท"
                valueStyle={{ color: '#1677ff', fontWeight: 700 }}
              />
            </Col>
            <Col xs={24} sm={12}>
              <Descriptions
                size="small"
                column={1}
                items={[
                  { key: 'ref', label: 'รหัสอ้างอิง', children: result.transRef || '—' },
                  { key: 'date', label: 'วันที่', children: result.date || '—' },
                ]}
              />
            </Col>
          </Row>
        </Section>
      )}

      {/* Sender + Receiver */}
      {result.easySlipOk && (
        <Row gutter={[16, 16]}>
          <Col xs={24} sm={12}>
            <PartyCard title="ผู้ส่ง" party={result.sender} accent="#94a3b8" />
          </Col>
          <Col xs={24} sm={12}>
            <PartyCard title="ผู้รับ" party={result.receiver} accent="#1677ff" />
          </Col>
        </Row>
      )}

      {/* Receiver verification */}
      {result.easySlipOk && (
        <Section title="ตรวจสอบบัญชีผู้รับ">
          {!result.receiverVerification.configured ? (
            <Alert
              type="info"
              showIcon
              message="ยังไม่ได้ตั้งค่าบัญชีหอพัก"
              description="ระบบยังไม่สามารถตรวจสอบได้ว่าสลิปนี้โอนเข้าบัญชีที่ถูกต้องหรือไม่ — ตั้งค่าได้ในหน้า Bill Template"
            />
          ) : result.receiverVerification.valid ? (
            <Space direction="vertical" size={4}>
              <Tag color="green" style={{ fontSize: 13 }}>
                ผ่าน · {result.receiverVerification.matched}
              </Tag>
              <Text type="secondary" style={{ fontSize: 12 }}>
                {result.receiverVerification.reason}
              </Text>
            </Space>
          ) : (
            <Space direction="vertical" size={4}>
              <Tag color="red" style={{ fontSize: 13 }}>
                ไม่ผ่าน
              </Tag>
              <Text type="secondary" style={{ fontSize: 12 }}>
                {result.receiverVerification.reason}
              </Text>
            </Space>
          )}
        </Section>
      )}

      {/* Bill matching */}
      {result.easySlipOk && (
        <Section title="จับคู่กับบิล">
          {!result.billMatch.roomChecked ? (
            <Alert
              type="info"
              showIcon
              message="ไม่ได้เลือกห้อง"
              description="เลือกห้องด้านบนเพื่อดูว่าสลิปนี้จะถูกจับคู่กับบิลใด"
            />
          ) : result.billMatch.matchedBills.length === 0 ? (
            <Alert
              type="warning"
              showIcon
              message="ยอดไม่ตรงกับบิลค้างของห้องนี้"
              description={
                result.billMatch.unmatchedReason === 'no_pending_bills'
                  ? 'ห้องนี้ไม่มีบิลค้างชำระ'
                  : 'ยอดในสลิปไม่ตรงกับบิลใดบิลหนึ่ง หรือผลรวมของบิลที่เก่าสุด'
              }
            />
          ) : (
            <Space direction="vertical" size={8} style={{ width: '100%' }}>
              <Space wrap>
                <Tag color="green" style={{ fontSize: 13 }}>
                  จับคู่ได้ {result.billMatch.matchedBills.length} บิล
                </Tag>
                <Tag color="blue">
                  {result.billMatch.strategy === 'single'
                    ? 'จ่ายบิลเดียว'
                    : 'แบ่งจ่ายหลายบิล (Split Pay)'}
                </Tag>
              </Space>
              <div
                style={{
                  border: '1px solid #e5e7eb',
                  borderRadius: 6,
                  overflow: 'hidden',
                }}
              >
                {result.billMatch.matchedBills.map((b, i) => (
                  <div
                    key={b.id}
                    style={{
                      padding: '10px 12px',
                      borderTop: i === 0 ? 'none' : '1px solid #f1f5f9',
                      display: 'flex',
                      justifyContent: 'space-between',
                      gap: 12,
                      alignItems: 'center',
                      background: '#fff',
                    }}
                  >
                    <div>
                      <Text strong>{thaiMonth(b.month)} {b.year + 543}</Text>
                      <Text type="secondary" style={{ display: 'block', fontSize: 12 }}>
                        {b.billNumber}
                      </Text>
                    </div>
                    <Text strong style={{ color: '#1677ff' }}>
                      {formatTHB(b.grandTotal)} บาท
                    </Text>
                  </div>
                ))}
              </div>
            </Space>
          )}
        </Section>
      )}
    </Space>
  )
}

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div>
      <Text strong style={{ display: 'block', marginBottom: 8, color: '#475569' }}>
        {title}
      </Text>
      {children}
    </div>
  )
}

function PartyCard({
  title,
  party,
  accent,
}: {
  title: string
  party?: SlipParty
  accent: string
}) {
  const name = party?.account.name.th || party?.account.name.en || '—'
  const bank = party?.bank.name || party?.bank.short || '—'
  const account =
    party?.account.bank.account || party?.account.proxy.account || '—'
  return (
    <div
      style={{
        border: `1px solid ${accent}33`,
        borderRadius: 8,
        padding: 12,
        background: `${accent}08`,
      }}
    >
      <Text strong style={{ color: accent, fontSize: 12, display: 'block', marginBottom: 6 }}>
        {title}
      </Text>
      <Text style={{ display: 'block', fontWeight: 600 }}>{name}</Text>
      <Text type="secondary" style={{ display: 'block', fontSize: 12 }}>
        {bank}
      </Text>
      <Text type="secondary" style={{ display: 'block', fontSize: 12 }}>
        {account}
      </Text>
    </div>
  )
}

function thaiMonth(m: number): string {
  const names = [
    'มกราคม', 'กุมภาพันธ์', 'มีนาคม', 'เมษายน',
    'พฤษภาคม', 'มิถุนายน', 'กรกฎาคม', 'สิงหาคม',
    'กันยายน', 'ตุลาคม', 'พฤศจิกายน', 'ธันวาคม',
  ]
  return names[m - 1] ?? `เดือน ${m}`
}

function formatTHB(v: number): string {
  return v.toLocaleString('th-TH', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
}
