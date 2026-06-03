import {
  ArrowLeftOutlined,
  CheckCircleOutlined,
  CopyOutlined,
  ExclamationCircleOutlined,
  ExperimentOutlined,
  EyeOutlined,
  EyeInvisibleOutlined,
  SaveOutlined,
} from '@ant-design/icons'
import {
  Alert,
  App as AntApp,
  Breadcrumb,
  Button,
  Card,
  Col,
  Descriptions,
  Divider,
  Input,
  Row,
  Skeleton,
  Space,
  Switch,
  Tabs,
  Tag,
  Typography,
} from 'antd'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { apartments, apartmentRole, type Apartment } from '../lib/apartments'
import {
  lineSettingsApi,
  type LineBotInfo,
  type LineSettings,
} from '../lib/lineSettings'
import {
  SAMPLE_VARS,
  SUPPORTED_PLACEHOLDERS,
  renderTemplate,
} from '../lib/messageTemplate'

const { Title, Paragraph, Text } = Typography

export function LineSettingsPage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message } = AntApp.useApp()

  const [apartment, setApartment] = useState<Apartment | null>(null)
  const [settings, setSettings] = useState<LineSettings | null>(null)
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [botInfo, setBotInfo] = useState<LineBotInfo | null>(null)

  // Form state — separate from `settings` because tokens are write-only.
  const [accessToken, setAccessToken] = useState('')
  const [channelSecret, setChannelSecret] = useState('')
  const [showAccessToken, setShowAccessToken] = useState(false)
  const [showChannelSecret, setShowChannelSecret] = useState(false)
  const [lineOfficialId, setLineOfficialId] = useState('')
  const [basicId, setBasicId] = useState('')
  const [enabled, setEnabled] = useState(false)
  const [aiEnabled, setAiEnabled] = useState(false)
  const [messageMonthlyBill, setMessageMonthlyBill] = useState('')
  const [messageMoveInBill, setMessageMoveInBill] = useState('')
  const [activeTab, setActiveTab] = useState<'monthly' | 'moveIn'>('monthly')
  const monthlyTextareaRef = useRef<any>(null)
  const moveInTextareaRef = useRef<any>(null)

  const fillFromSettings = useCallback((s: LineSettings) => {
    setSettings(s)
    setAccessToken('')
    setChannelSecret('')
    setLineOfficialId(s.lineOfficialId)
    setBasicId(s.basicId)
    setEnabled(s.enabled)
    setAiEnabled(s.aiEnabled)
    setMessageMonthlyBill(s.messageMonthlyBill || s.defaultMessageMonthlyBill)
    setMessageMoveInBill(s.messageMoveInBill || s.defaultMessageMoveInBill)
  }, [])

  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    Promise.all([apartments.get(apartmentId), lineSettingsApi.fetch(apartmentId)])
      .then(([ap, s]) => {
        if (!alive) return
        setApartment(ap)
        fillFromSettings(s)
      })
      .catch((err: any) => {
        if (!alive) return
        if (err?.status === 404) {
          void message.error('ไม่พบหอพัก')
          navigate('/apartments', { replace: true })
          return
        }
        void message.error(err?.message ?? 'โหลดการตั้งค่าไม่สำเร็จ')
      })
    return () => {
      alive = false
    }
  }, [apartmentId, message, navigate, fillFromSettings])

  async function handleSave() {
    if (!apartmentId) return
    setSaving(true)
    try {
      const updated = await lineSettingsApi.save(apartmentId, {
        channelAccessToken: accessToken.trim() || undefined,
        channelSecret: channelSecret.trim() || undefined,
        lineOfficialId: lineOfficialId.trim(),
        basicId: basicId.trim(),
        enabled,
        aiEnabled,
        messageMonthlyBill,
        messageMoveInBill,
      })
      fillFromSettings(updated)
      void message.success('บันทึกการตั้งค่าเรียบร้อย')
    } catch (err: any) {
      void message.error(err?.message ?? 'บันทึกไม่สำเร็จ')
    } finally {
      setSaving(false)
    }
  }

  async function handleTest() {
    if (!apartmentId) return
    setTesting(true)
    try {
      const info = await lineSettingsApi.test(apartmentId)
      setBotInfo(info)
      void message.success(`เชื่อมต่อ LINE สำเร็จ — ${info.displayName}`)
      // Refresh settings so an auto-filled basicId shows up.
      const fresh = await lineSettingsApi.fetch(apartmentId)
      fillFromSettings(fresh)
    } catch (err: any) {
      setBotInfo(null)
      void message.error(err?.message ?? 'ทดสอบไม่สำเร็จ')
    } finally {
      setTesting(false)
    }
  }

  function copyToClipboard(value: string, label: string) {
    void navigator.clipboard.writeText(value).then(
      () => message.success(`คัดลอก${label}แล้ว`),
      () => message.error('คัดลอกไม่สำเร็จ'),
    )
  }

  if (!settings) {
    return (
      <div className="space-y-6">
        <Card className="border-sky-900/10"><Skeleton active paragraph={{ rows: 8 }} /></Card>
      </div>
    )
  }

  const fullyConfigured = settings.hasAccessToken && settings.hasChannelSecret

  return (
    <div className="mx-auto max-w-4xl space-y-4">
      <Breadcrumb
        items={[
          { title: <Link to="/">หน้าหลัก</Link> },
          { title: <Link to="/apartments">หอพักของฉัน</Link> },
          { title: <Link to={`/apartments/${apartmentId}/rooms`}>{apartment?.name ?? '...'}</Link> },
          { title: 'ตั้งค่า LINE' },
        ]}
      />

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <Button icon={<ArrowLeftOutlined />} onClick={() => navigate(`/apartments/${apartmentId}/rooms`)} />
          <div>
            <Title level={3} className="!mb-0">
              <span className="mr-2 text-[#06c755]">●</span>
              ตั้งค่า LINE Official Account
            </Title>
            <Paragraph className="!mb-0 text-sm text-slate-500">
              สำหรับหอพัก {apartment?.name ?? '...'}
            </Paragraph>
          </div>
        </div>
        <Tag color={fullyConfigured && enabled ? 'green' : 'default'} icon={fullyConfigured && enabled ? <CheckCircleOutlined /> : <ExclamationCircleOutlined />}>
          {fullyConfigured && enabled ? 'พร้อมใช้งาน' : fullyConfigured ? 'ตั้งค่าแล้ว (ปิดอยู่)' : 'ยังไม่ได้ตั้งค่า'}
        </Tag>
      </div>

      {!fullyConfigured && (
        <Alert
          type="info"
          showIcon
          message="ขั้นตอนตั้งค่า"
          description={
            <ol className="ml-4 list-decimal space-y-1 text-sm">
              <li>สร้าง Provider + Messaging API Channel ใน <a href="https://developers.line.biz/console/" target="_blank" rel="noreferrer">LINE Developers Console</a></li>
              <li>คัดลอก <strong>Channel Secret</strong> (Basic settings) และ <strong>Channel Access Token</strong> (Messaging API) มากรอกด้านล่าง</li>
              <li>คัดลอก <strong>Webhook URL</strong> ด้านล่างไปวางใน Messaging API → Webhook URL และเปิด "Use webhook"</li>
              <li>ปิด "Auto-reply messages" ใน LINE Official Account Manager (จะรบกวนระบบจองรหัส)</li>
              <li>กดปุ่ม <strong>"ทดสอบเชื่อมต่อ"</strong> ด้านล่างเพื่อยืนยัน</li>
            </ol>
          }
        />
      )}

      <Card title={<Text strong>🔑 Channel credentials</Text>} className="border-sky-900/10">
        {apartmentRole.canEditPrivileged(apartment) ? (
          <div className="space-y-4">
            <div>
              <div className="mb-1 flex items-center justify-between">
                <Text type="secondary" className="text-xs">Channel Access Token</Text>
                {settings.hasAccessToken && (
                  <Text type="secondary" className="text-xs">
                    ปัจจุบัน: <code className="rounded bg-slate-100 px-1">{settings.channelAccessTokenMasked}</code>
                  </Text>
                )}
              </div>
              <Input.Password
                placeholder={settings.hasAccessToken ? 'ปล่อยว่างไว้เพื่อไม่เปลี่ยน' : 'วาง Channel Access Token จาก LINE Developers'}
                value={accessToken}
                onChange={(e) => setAccessToken(e.target.value)}
                visibilityToggle={{
                  visible: showAccessToken,
                  onVisibleChange: setShowAccessToken,
                }}
                iconRender={(visible) => (visible ? <EyeOutlined /> : <EyeInvisibleOutlined />)}
              />
            </div>
            <div>
              <div className="mb-1 flex items-center justify-between">
                <Text type="secondary" className="text-xs">Channel Secret</Text>
                {settings.hasChannelSecret && (
                  <Text type="secondary" className="text-xs">
                    ปัจจุบัน: <code className="rounded bg-slate-100 px-1">{settings.channelSecretMasked}</code>
                  </Text>
                )}
              </div>
              <Input.Password
                placeholder={settings.hasChannelSecret ? 'ปล่อยว่างไว้เพื่อไม่เปลี่ยน' : 'วาง Channel Secret จาก LINE Developers'}
                value={channelSecret}
                onChange={(e) => setChannelSecret(e.target.value)}
                visibilityToggle={{
                  visible: showChannelSecret,
                  onVisibleChange: setShowChannelSecret,
                }}
                iconRender={(visible) => (visible ? <EyeOutlined /> : <EyeInvisibleOutlined />)}
              />
            </div>
          </div>
        ) : (
          /* Manager / unknown-role view — credentials are sensitive,
             hidden entirely. Backend would 403 the save anyway; this
             keeps the UI honest about what they can actually do. */
          <Alert
            type="info"
            showIcon
            message="ตำแหน่งของคุณไม่มีสิทธิ์แก้ไข Channel Credentials"
            description={
              <span>
                เฉพาะ <Text strong>เจ้าของ</Text> และ <Text strong>เจ้าของร่วม</Text> เท่านั้นที่สามารถดู/แก้ไข Channel Access Token และ Channel Secret ของหอพักนี้ได้
                {settings.hasAccessToken && (
                  <> · ตอนนี้สถานะ: <Text strong type="success">ตั้งค่าแล้ว</Text></>
                )}
              </span>
            }
          />
        )}
      </Card>

      <Card title={<Text strong>🌐 Webhook URL</Text>} className="border-sky-900/10">
        <Paragraph className="!mb-2 text-sm text-slate-600">
          วาง URL นี้ใน LINE Developers Console → Messaging API → Webhook URL จากนั้นเปิด <em>"Use webhook"</em>
        </Paragraph>
        <Row gutter={8}>
          <Col flex="auto">
            <Input value={settings.webhookUrl} readOnly className="!font-mono !text-xs" />
          </Col>
          <Col>
            <Button icon={<CopyOutlined />} onClick={() => copyToClipboard(settings.webhookUrl, 'Webhook URL')}>
              คัดลอก
            </Button>
          </Col>
        </Row>
      </Card>

      <Card title={<Text strong>🏷 ข้อมูล LINE Official Account (ทางเลือก)</Text>} className="border-sky-900/10">
        <Row gutter={12}>
          <Col xs={24} sm={12}>
            <Text type="secondary" className="text-xs">LINE Official ID (สำหรับแสดงผล)</Text>
            <Input
              placeholder="@m-house"
              value={lineOfficialId}
              onChange={(e) => setLineOfficialId(e.target.value)}
            />
          </Col>
          <Col xs={24} sm={12}>
            <Text type="secondary" className="text-xs">Basic ID (สำหรับลิงก์เพิ่มเพื่อน)</Text>
            <Input
              placeholder="@xxx (กดทดสอบเพื่อเติมอัตโนมัติ)"
              value={basicId}
              onChange={(e) => setBasicId(e.target.value)}
            />
          </Col>
        </Row>
        {settings.friendUrl && (
          <>
            <Divider className="!my-3" />
            <div className="flex flex-wrap items-center gap-2">
              <Text type="secondary" className="text-xs">ลิงก์เพิ่มเพื่อน:</Text>
              <a href={settings.friendUrl} target="_blank" rel="noreferrer" className="text-sm">
                {settings.friendUrl}
              </a>
              <Button size="small" icon={<CopyOutlined />} onClick={() => copyToClipboard(settings.friendUrl, 'ลิงก์เพิ่มเพื่อน')}>
                คัดลอก
              </Button>
            </div>
          </>
        )}
      </Card>

      <Card title={<Text strong>💬 ข้อความที่จะส่งพร้อมบิล</Text>} className="border-sky-900/10">
        <Paragraph className="!mb-2 text-sm text-slate-600">
          ระบบจะแทนที่ <code className="rounded bg-slate-100 px-1">{'{ตัวแปร}'}</code> ด้วยข้อมูลของบิลแต่ละใบก่อนส่ง
          ผู้ส่งสามารถปรับแก้ข้อความนี้ได้อีกครั้งก่อนกดส่งจริง
        </Paragraph>
        <Tabs
          activeKey={activeTab}
          onChange={(k) => setActiveTab(k as 'monthly' | 'moveIn')}
          items={[
            {
              key: 'monthly',
              label: 'บิลรายเดือน',
              children: (
                <MessageTemplateEditor
                  ref={monthlyTextareaRef}
                  value={messageMonthlyBill}
                  onChange={setMessageMonthlyBill}
                  defaultValue={settings.defaultMessageMonthlyBill}
                />
              ),
            },
            {
              key: 'moveIn',
              label: 'บิลแรกเข้า',
              children: (
                <MessageTemplateEditor
                  ref={moveInTextareaRef}
                  value={messageMoveInBill}
                  onChange={setMessageMoveInBill}
                  defaultValue={settings.defaultMessageMoveInBill}
                />
              ),
            },
          ]}
        />
      </Card>

      <Card className="border-sky-900/10">
        <Row align="middle" gutter={12}>
          <Col flex="auto">
            <Text strong>เปิดใช้งานสำหรับหอพักนี้</Text>
            <div className="text-xs text-slate-500">เมื่อปิด ระบบจะไม่ส่งบิลทาง LINE</div>
          </Col>
          <Col>
            <Switch checked={enabled} onChange={setEnabled} />
          </Col>
        </Row>
      </Card>

      <Card className="border-sky-900/10">
        <Row align="middle" gutter={12}>
          <Col flex="auto">
            <Text strong>🤖 ผู้ช่วย AI ตอบข้อความผู้เช่า (เบต้า)</Text>
            <div className="text-xs text-slate-500">
              เมื่อเปิด ผู้เช่าที่เชื่อม LINE แล้วสามารถพิมพ์ถามเรื่อง <strong>บิลค่าเช่า/ค่าน้ำค่าไฟ</strong> และระบบจะตอบอัตโนมัติด้วย AI (ใช้ Google Gemini ฟรี)
              <br />
              <span className="text-amber-600">ปัจจุบันรองรับเฉพาะการ "ดูบิล" — เรื่องอื่นๆ AI จะแนะนำให้ติดต่อเจ้าของหอ</span>
            </div>
          </Col>
          <Col>
            <Switch checked={aiEnabled} onChange={setAiEnabled} />
          </Col>
        </Row>
      </Card>

      <div className="flex flex-wrap justify-end gap-2">
        <Button icon={<ExperimentOutlined />} onClick={handleTest} loading={testing} disabled={!settings.hasAccessToken && !accessToken.trim()}>
          ทดสอบเชื่อมต่อ
        </Button>
        <Button type="primary" icon={<SaveOutlined />} onClick={handleSave} loading={saving} size="large">
          บันทึก
        </Button>
      </div>

      {botInfo && (
        <Card title={<Text strong>✅ ผลการทดสอบ</Text>} className="border-emerald-200 bg-emerald-50/30">
          <Descriptions column={1} size="small">
            <Descriptions.Item label="Display Name">{botInfo.displayName}</Descriptions.Item>
            <Descriptions.Item label="Basic ID">{botInfo.basicId}</Descriptions.Item>
            <Descriptions.Item label="User ID">{botInfo.userId}</Descriptions.Item>
            <Descriptions.Item label="Chat Mode">{botInfo.chatMode}</Descriptions.Item>
          </Descriptions>
        </Card>
      )}

      <Space className="!w-full justify-end !mt-4">
        <Button onClick={() => navigate(`/apartments/${apartmentId}/line-users`)}>
          ดูผู้ใช้ LINE ของหอพัก →
        </Button>
      </Space>
    </div>
  )
}

// ─── Message template sub-editor ───────────────────────────────────────────

import { forwardRef, useImperativeHandle } from 'react'

type MessageTemplateEditorProps = {
  value: string
  onChange: (next: string) => void
  defaultValue: string
}

// forwardRef so the parent can focus the textarea after a placeholder click
// (we currently don't, but it keeps the API future-proof).
const MessageTemplateEditor = forwardRef<unknown, MessageTemplateEditorProps>(
  function MessageTemplateEditor({ value, onChange, defaultValue }, ref) {
    const taRef = useRef<any>(null)
    useImperativeHandle(ref, () => taRef.current)

    const preview = useMemo(() => renderTemplate(value, SAMPLE_VARS), [value])

    function insertPlaceholder(name: string) {
      const ta = taRef.current?.resizableTextArea?.textArea as HTMLTextAreaElement | undefined
      const token = `{${name}}`
      if (!ta) {
        onChange(value + token)
        return
      }
      const start = ta.selectionStart ?? value.length
      const end = ta.selectionEnd ?? value.length
      const next = value.slice(0, start) + token + value.slice(end)
      onChange(next)
      // restore caret right after the inserted token
      requestAnimationFrame(() => {
        ta.focus()
        const pos = start + token.length
        ta.setSelectionRange(pos, pos)
      })
    }

    return (
      <div className="space-y-3">
        <div>
          <Text type="secondary" className="text-xs">ตัวแปรที่ใช้ได้ (กดเพื่อแทรก)</Text>
          <div className="mt-1 flex flex-wrap gap-1">
            {SUPPORTED_PLACEHOLDERS.map((name) => (
              <Tag
                key={name}
                color="blue"
                className="!cursor-pointer"
                onClick={() => insertPlaceholder(name)}
              >
                {`{${name}}`}
              </Tag>
            ))}
          </div>
        </div>
        <Input.TextArea
          ref={taRef}
          rows={6}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder="พิมพ์ข้อความที่นี่..."
        />
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Text type="secondary" className="text-xs">
            ใช้ค่าตัวอย่าง: ห้อง M105 · คุณตัวอย่าง · 4,500 บาท
          </Text>
          <Button size="small" onClick={() => onChange(defaultValue)}>
            รีเซ็ตเป็นค่าเริ่มต้น
          </Button>
        </div>
        <div className="rounded-lg border border-emerald-200 bg-emerald-50/40 p-3">
          <Text type="secondary" className="text-xs">📱 ตัวอย่างที่จะส่ง</Text>
          <div className="mt-1 whitespace-pre-line text-sm">
            {preview || <span className="italic text-slate-400">(ว่าง)</span>}
          </div>
        </div>
      </div>
    )
  },
)
