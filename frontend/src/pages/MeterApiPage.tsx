import {
  ApiOutlined,
  CopyOutlined,
  DeleteOutlined,
  KeyOutlined,
  ReloadOutlined,
} from '@ant-design/icons'
import {
  Alert,
  App as AntApp,
  Button,
  Card,
  Descriptions,
  Popconfirm,
  Skeleton,
  Space,
  Tag,
  Typography,
} from 'antd'
import { useCallback, useEffect, useState } from 'react'
import { useParams } from 'react-router-dom'
import { meterApiKeyApi, type MeterApiKeyStatus } from '../lib/meterApi'

const { Title, Paragraph, Text } = Typography

/** มิเตอร์ดิจิทัล (API) — generate/revoke the per-apartment API key and show
 *  the integration docs a meter-gateway vendor needs. The raw key appears
 *  exactly once (at generation); afterwards only its prefix is shown. */
export function MeterApiPage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const { message } = AntApp.useApp()

  const [status, setStatus] = useState<MeterApiKeyStatus | null>(null)
  const [freshKey, setFreshKey] = useState<string | null>(null)
  const [working, setWorking] = useState(false)

  const load = useCallback(async () => {
    try {
      setStatus(await meterApiKeyApi.fetch(apartmentId))
    } catch {
      message.error('โหลดข้อมูลไม่สำเร็จ')
    }
  }, [apartmentId, message])

  useEffect(() => {
    void load()
  }, [load])

  const generate = async () => {
    setWorking(true)
    try {
      const res = await meterApiKeyApi.generate(apartmentId)
      setFreshKey(res.apiKey)
      await load()
      message.success('สร้าง API key แล้ว — คัดลอกเก็บไว้ตอนนี้ ระบบจะไม่แสดงซ้ำ')
    } catch {
      message.error('สร้างคีย์ไม่สำเร็จ')
    } finally {
      setWorking(false)
    }
  }

  const revoke = async () => {
    setWorking(true)
    try {
      await meterApiKeyApi.revoke(apartmentId)
      setFreshKey(null)
      await load()
      message.success('ยกเลิกคีย์แล้ว — อุปกรณ์ที่ใช้คีย์เดิมจะส่งข้อมูลไม่ได้อีก')
    } catch {
      message.error('ยกเลิกคีย์ไม่สำเร็จ')
    } finally {
      setWorking(false)
    }
  }

  const copy = (text: string) => {
    void navigator.clipboard.writeText(text)
    message.success('คัดลอกแล้ว')
  }

  const apiBase = `${window.location.origin}/api/external/v1`

  const curlSubmit = `curl -X POST ${apiBase}/meter-readings \\
  -H "X-API-Key: sbh_xxxxxxxxxxxxxxxx" \\
  -H "Content-Type: application/json" \\
  -d '{
    "readings": [
      { "room": "M101", "water": 1234.5, "electric": 8765 },
      { "room": "M102", "electric": 4321 }
    ]
  }'`

  return (
    <div className="mx-auto max-w-4xl space-y-4">
      <div>
        <Title level={4} className="!mb-1">
          <ApiOutlined className="mr-2" />
          มิเตอร์ดิจิทัล (API)
        </Title>
        <Paragraph type="secondary" className="!mb-0">
          เชื่อมระบบมิเตอร์อัจฉริยะ/มิเตอร์ดิจิทัลของคุณ ให้ส่งเลขมิเตอร์น้ำ–ไฟปัจจุบันเข้ามาอัตโนมัติ
          — ตอนสร้างบิล ช่องมิเตอร์จะถูกเติมให้เองโดยไม่ต้องเดินจดมิเตอร์
        </Paragraph>
      </div>

      <Card
        title={
          <span>
            <KeyOutlined className="mr-2" />
            API Key ของหอพักนี้
          </span>
        }
      >
        {status === null ? (
          <Skeleton active paragraph={{ rows: 2 }} />
        ) : (
          <Space direction="vertical" className="w-full" size="middle">
            {freshKey && (
              <Alert
                type="success"
                showIcon
                message="คีย์ใหม่ของคุณ — แสดงครั้งเดียวเท่านั้น คัดลอกเก็บไว้เลย"
                description={
                  <Space.Compact className="w-full">
                    <Text code copyable={false} className="grow break-all py-1">
                      {freshKey}
                    </Text>
                    <Button icon={<CopyOutlined />} onClick={() => copy(freshKey)}>
                      คัดลอก
                    </Button>
                  </Space.Compact>
                }
              />
            )}

            {status.exists ? (
              <Descriptions size="small" column={1} bordered>
                <Descriptions.Item label="สถานะ">
                  <Tag color="green">ใช้งานอยู่</Tag>
                </Descriptions.Item>
                <Descriptions.Item label="คีย์ (ขึ้นต้น)">
                  <Text code>{status.prefix}…</Text>
                </Descriptions.Item>
                <Descriptions.Item label="สร้างเมื่อ">
                  {status.createdAt ? new Date(status.createdAt).toLocaleString('th-TH') : '-'}
                </Descriptions.Item>
                <Descriptions.Item label="ใช้งานล่าสุด">
                  {status.lastUsedAt
                    ? new Date(status.lastUsedAt).toLocaleString('th-TH')
                    : 'ยังไม่เคยถูกใช้'}
                </Descriptions.Item>
              </Descriptions>
            ) : (
              <Alert
                type="info"
                showIcon
                message="ยังไม่มี API key — กดสร้างเพื่อเริ่มเชื่อมต่อ"
              />
            )}

            <Space wrap>
              <Button
                type="primary"
                icon={<ReloadOutlined />}
                loading={working}
                onClick={() => void generate()}
              >
                {status.exists ? 'สร้างคีย์ใหม่ (คีย์เดิมใช้ไม่ได้ทันที)' : 'สร้าง API key'}
              </Button>
              {status.exists && (
                <Popconfirm
                  title="ยกเลิกคีย์นี้?"
                  description="อุปกรณ์ที่ใช้คีย์นี้จะส่งข้อมูลเข้าไม่ได้อีก"
                  okText="ยกเลิกคีย์"
                  cancelText="กลับ"
                  onConfirm={() => void revoke()}
                >
                  <Button danger icon={<DeleteOutlined />} loading={working}>
                    ยกเลิกคีย์
                  </Button>
                </Popconfirm>
              )}
            </Space>
          </Space>
        )}
      </Card>

      <Card title="วิธีเชื่อมต่อ (สำหรับผู้ดูแลระบบมิเตอร์)">
        <Space direction="vertical" size="middle" className="w-full">
          <Paragraph className="!mb-0">
            ทุกคำขอต้องแนบคีย์ในเฮดเดอร์ <Text code>X-API-Key</Text> (หรือ{' '}
            <Text code>Authorization: Bearer …</Text>) — คีย์ผูกกับหอพักนี้เท่านั้น
            อ้างอิงห้องด้วย <b>เลขห้อง</b> ตามหน้า "ห้องพัก" (ตัวใหญ่เล็ก/ช่องว่างไม่มีผล)
          </Paragraph>

          <div>
            <Text strong>1) ส่งเลขมิเตอร์ปัจจุบัน (สะสม) — ครั้งละหลายห้องได้</Text>
            <pre className="mt-2 overflow-x-auto rounded-lg bg-neutral-900 p-3 text-xs leading-5 text-neutral-100">
              {curlSubmit}
            </pre>
            <Paragraph type="secondary" className="!mb-0 text-xs">
              • <Text code>water</Text>/<Text code>electric</Text> คือ "เลขที่หน้าจอมิเตอร์ตอนนี้"
              (ค่าสะสม) — ระบบเก็บเป็น "เลขหลัง" ของงวดปัจจุบัน แล้วดึง "เลขก่อน"
              จากงวดที่แล้วให้อัตโนมัติ • ส่งบ่อยแค่ไหนก็ได้ (ทุก 15 นาทีก็ได้) —
              ค่าเดิมซ้ำจะไม่ถูกเขียนทับ (ตอบ <Text code>unchanged</Text>) ค่าใหม่จะอัปเดตเลขล่าสุดของเดือนนั้น
              • <b>ถ้าห้องนั้นออกบิลเดือนนี้ไปแล้ว</b> เลขที่ส่งมาจะถูกเก็บเป็นของ <b>เดือนถัดไป</b> อัตโนมัติ
              (ตอบ <Text code>rolled: true</Text> + <Text code>period</Text>) โดยใช้เลขหลังในบิลเป็นเลขก่อนของเดือนใหม่
              — เดือนที่ออกบิลแล้วจะไม่ถูกแก้ • ระบุ <Text code>"year"</Text>/
              <Text code>"month"</Text> (ค.ศ.) ได้ถ้าต้องการยิงย้อนงวดหรือบังคับงวด (ระบบจะเขียนตามที่ระบุ ไม่เลื่อน) • สูงสุด 200
              ห้องต่อคำขอ (ห้ามซ้ำห้องในคำขอเดียว), เนื้อหาไม่เกิน 1 MB, 120 คำขอ/นาที
              (เกินแล้วได้ 429 พร้อมเฮดเดอร์ <Text code>Retry-After</Text>) •
              ฟิลด์อื่นที่ระบบไม่รู้จัก (เช่น <Text code>deviceId</Text>) แนบมาได้
              ระบบจะไม่สนใจ • ผลลัพธ์เป็นรายห้อง — ห้องที่ผิดจะได้{' '}
              <Text code>error</Text> เฉพาะห้องนั้น ห้องอื่นบันทึกตามปกติ
            </Paragraph>
          </div>

          <div>
            <Text strong>2) ตรวจรายชื่อห้อง + ค่าที่บันทึกแล้ว</Text>
            <pre className="mt-2 overflow-x-auto rounded-lg bg-neutral-900 p-3 text-xs leading-5 text-neutral-100">
              {`curl ${apiBase}/rooms -H "X-API-Key: sbh_xxxxxxxxxxxxxxxx"`}
            </pre>
          </div>

          <div>
            <Text strong>3) ทดสอบการเชื่อมต่อ</Text>
            <pre className="mt-2 overflow-x-auto rounded-lg bg-neutral-900 p-3 text-xs leading-5 text-neutral-100">
              {`curl ${apiBase}/me -H "X-API-Key: sbh_xxxxxxxxxxxxxxxx"`}
            </pre>
          </div>

          <Alert
            type="warning"
            showIcon
            message="ข้อควรระวัง"
            description={
              <ul className="mb-0 list-disc pl-5 text-sm">
                <li>คีย์เห็นครั้งเดียวตอนสร้าง — ถ้าหาย ให้สร้างคีย์ใหม่ (คีย์เดิมถูกยกเลิกทันที)</li>
                <li>สร้าง/ยกเลิกคีย์ได้เฉพาะเจ้าของหอและเจ้าของร่วม — และควรสร้างคีย์ใหม่ทุกครั้งที่มีการเปลี่ยนทีมงานหรือเปลี่ยนผู้ให้บริการมิเตอร์</li>
                <li>ค่าที่ส่งมาแก้ทับได้ตอนสร้างบิล — แอดมินตรวจ/แก้เลขในหน้า "สร้างบิล" ได้ตามปกติ</li>
                <li>ถ้าเลขที่ส่งมาต่ำกว่าเลขงวดก่อน ระบบยังบันทึกให้ แต่จะติดธง <Text code>value_below_previous</Text> ในคำตอบ (เช่น กรณีเปลี่ยนมิเตอร์ใหม่)</li>
                <li>ถ้าตั้งค่าบิลไว้โดยไม่มีรายการมิเตอร์น้ำ/ไฟที่ตรงกัน ระบบจะตอบ <Text code>no_water_meter_item</Text>/<Text code>no_electric_meter_item</Text> — เพิ่มรายการมิเตอร์ในหน้า "ตั้งค่าบิลรายเดือน" ก่อน</li>
              </ul>
            }
          />
        </Space>
      </Card>
    </div>
  )
}
