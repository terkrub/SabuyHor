import { App as AntApp, Alert, Button, Card, Input, Skeleton, Upload } from 'antd'
import { DeleteOutlined, UploadOutlined } from '@ant-design/icons'
import { useEffect, useState, type ReactNode } from 'react'
import { useParams } from 'react-router-dom'
import {
  apartmentProfileApi,
  EMPTY_PROFILE,
  type ApartmentProfile,
} from '../lib/apartmentProfile'
import { fileToDataUrl, resizeImage } from '../lib/imageUpload'
import { extractPromptPayFromDataUrl } from '../lib/promptpay'

export function ApartmentProfilePage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const { message } = AntApp.useApp()
  const [p, setP] = useState<ApartmentProfile>(EMPTY_PROFILE)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [ppDetected, setPpDetected] = useState<string | null>(null)

  useEffect(() => {
    if (!apartmentId) return
    apartmentProfileApi
      .fetch(apartmentId)
      .then((prof) => {
        if (prof) {
          setP({ ...EMPTY_PROFILE, ...prof })
          setPpDetected(prof.promptPayId ?? null)
        }
      })
      .catch(() => message.error('โหลดข้อมูลหอพักไม่สำเร็จ'))
      .finally(() => setLoading(false))
  }, [apartmentId, message])

  const patch = (v: Partial<ApartmentProfile>) => setP((cur) => ({ ...cur, ...v }))

  async function onLogo(file: File) {
    try {
      const dataUrl = await fileToDataUrl(file)
      const resized = await resizeImage(dataUrl, 400, 400)
      patch({ logoDataUrl: resized })
    } catch {
      message.error('อ่านไฟล์โลโก้ไม่สำเร็จ')
    }
    return false
  }

  async function onQr(file: File) {
    try {
      const dataUrl = await fileToDataUrl(file)
      patch({ qrDataUrl: dataUrl })
      const pp = await extractPromptPayFromDataUrl(dataUrl)
      setPpDetected(pp?.value ?? null)
      if (!pp) message.warning('อ่าน PromptPay จาก QR ไม่ได้ — ตรวจสอบว่าเป็น QR พร้อมเพย์')
    } catch {
      message.error('อ่านไฟล์ QR ไม่สำเร็จ')
    }
    return false
  }

  async function save() {
    setSaving(true)
    try {
      const stored = await apartmentProfileApi.save(apartmentId, p)
      setP({ ...EMPTY_PROFILE, ...stored })
      setPpDetected(stored.promptPayId ?? null)
      message.success('บันทึกข้อมูลหอพักแล้ว — ใช้กับเอกสารทุกประเภท')
    } catch (e) {
      message.error((e as { message?: string })?.message ?? 'บันทึกไม่สำเร็จ')
    } finally {
      setSaving(false)
    }
  }

  if (loading) {
    return <Skeleton active className="mx-auto max-w-2xl" />
  }

  return (
    <div className="mx-auto max-w-2xl space-y-5 pb-8">
      <div>
        <h1 className="font-display text-xl font-semibold text-slate-800">
          ตั้งค่าหอพัก / การชำระเงิน
        </h1>
        <p className="mt-1 text-sm text-slate-500">
          ข้อมูลนี้ใช้ร่วมกันในเอกสารทุกประเภท (บิลรายเดือน, บิลแรกเข้า, ใบจอง, สัญญาเช่า)
          — แก้ที่นี่ที่เดียว แล้วมีผลกับทุกแม่แบบ
        </p>
      </div>

      <Card className="!rounded-xl" title="ข้อมูลหอพัก">
        <div className="space-y-4">
          <div>
            <div className="mb-1 text-sm text-slate-600">โลโก้</div>
            <div className="flex items-center gap-3">
              {p.logoDataUrl ? (
                <img
                  src={p.logoDataUrl}
                  alt="logo"
                  className="h-16 w-16 rounded-lg border border-slate-200 object-contain"
                />
              ) : (
                <div className="flex h-16 w-16 items-center justify-center rounded-lg border border-dashed border-slate-300 text-xs text-slate-400">
                  ไม่มี
                </div>
              )}
              <Upload accept="image/*" showUploadList={false} beforeUpload={onLogo}>
                <Button icon={<UploadOutlined />}>อัปโหลดโลโก้</Button>
              </Upload>
              {p.logoDataUrl && (
                <Button
                  icon={<DeleteOutlined />}
                  danger
                  type="text"
                  onClick={() => patch({ logoDataUrl: '' })}
                />
              )}
            </div>
          </div>
          <Field label="ชื่อหอพัก / ธุรกิจ">
            <Input
              value={p.businessName}
              onChange={(e) => patch({ businessName: e.target.value })}
              placeholder="เช่น หอพักสุขสบาย"
            />
          </Field>
          <Field label="ที่อยู่">
            <Input.TextArea
              value={p.address}
              onChange={(e) => patch({ address: e.target.value })}
              autoSize={{ minRows: 2, maxRows: 4 }}
              placeholder="ที่อยู่หอพัก"
            />
          </Field>
          <Field label="ช่องทางติดต่อ (โทร / LINE)">
            <Input
              value={p.contactLine}
              onChange={(e) => patch({ contactLine: e.target.value })}
              placeholder="เช่น โทร 08x-xxx-xxxx"
            />
          </Field>
        </div>
      </Card>

      <Card className="!rounded-xl" title="บัญชีรับเงิน">
        <div className="space-y-4">
          <Field label="ธนาคาร">
            <Input
              value={p.bankName}
              onChange={(e) => patch({ bankName: e.target.value })}
              placeholder="เช่น ไทยพาณิชย์"
            />
          </Field>
          <Field label="ชื่อบัญชี">
            <Input
              value={p.bankAccountName}
              onChange={(e) => patch({ bankAccountName: e.target.value })}
            />
          </Field>
          <Field label="ชื่อบัญชี (ภาษาอังกฤษ) — ไม่บังคับ">
            <Input
              value={p.bankAccountNameEn}
              onChange={(e) => patch({ bankAccountNameEn: e.target.value })}
              placeholder="ช่วยให้ตรวจสลิปแม่นขึ้น"
            />
          </Field>
          <Field label="เลขที่บัญชี">
            <Input
              value={p.bankAccountNumber}
              onChange={(e) => patch({ bankAccountNumber: e.target.value })}
            />
          </Field>
          <div>
            <div className="mb-1 text-sm text-slate-600">QR พร้อมเพย์</div>
            <div className="flex items-center gap-3">
              {p.qrDataUrl ? (
                <img
                  src={p.qrDataUrl}
                  alt="qr"
                  className="h-20 w-20 rounded-lg border border-slate-200 object-contain"
                />
              ) : (
                <div className="flex h-20 w-20 items-center justify-center rounded-lg border border-dashed border-slate-300 text-xs text-slate-400">
                  ไม่มี
                </div>
              )}
              <Upload accept="image/*" showUploadList={false} beforeUpload={onQr}>
                <Button icon={<UploadOutlined />}>อัปโหลด QR</Button>
              </Upload>
              {p.qrDataUrl && (
                <Button
                  icon={<DeleteOutlined />}
                  danger
                  type="text"
                  onClick={() => {
                    patch({ qrDataUrl: '' })
                    setPpDetected(null)
                  }}
                />
              )}
            </div>
            {p.qrDataUrl && (
              <div className="mt-2">
                {ppDetected ? (
                  <Alert
                    type="success"
                    showIcon
                    message={`ตรวจพบ PromptPay: ${ppDetected}`}
                  />
                ) : (
                  <Alert
                    type="warning"
                    showIcon
                    message="ยังอ่าน PromptPay จาก QR ไม่ได้ (จะอ่านอีกครั้งตอนบันทึก)"
                  />
                )}
              </div>
            )}
          </div>
          <Field label="ข้อความใต้ QR">
            <Input
              value={p.qrCaption}
              onChange={(e) => patch({ qrCaption: e.target.value })}
              placeholder="เช่น สแกนเพื่อชำระเงิน"
            />
          </Field>
        </div>
      </Card>

      <div className="flex justify-end">
        <Button type="primary" size="large" loading={saving} onClick={save}>
          บันทึก
        </Button>
      </div>
    </div>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <div className="mb-1 text-sm text-slate-600">{label}</div>
      {children}
    </div>
  )
}
