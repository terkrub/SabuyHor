import {
  BankOutlined,
  DeleteOutlined,
  PlusOutlined,
  SaveOutlined,
  SlidersOutlined,
  UploadOutlined,
} from '@ant-design/icons'
import { App, Button, Card, Input, InputNumber, Skeleton, Upload } from 'antd'
import { useEffect, useState } from 'react'
import { adminApi, packageCredits, type AdminConfig } from '../lib/admin'
import { fileToDataUrl, resizeImage } from '../lib/imageUpload'
import { extractPromptPayFromDataUrl } from '../lib/promptpay'

const nf = new Intl.NumberFormat('th-TH')

export function AdminConfigPage() {
  const { message } = App.useApp()
  const [cfg, setCfg] = useState<AdminConfig | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    let alive = true
    adminApi
      .config()
      .then((d) => alive && setCfg(d))
      .catch((e) => alive && message.error(e.message ?? 'โหลดตั้งค่าไม่สำเร็จ'))
      .finally(() => alive && setLoading(false))
    return () => {
      alive = false
    }
  }, [message])

  function patchTopup(p: Partial<AdminConfig['topup']>) {
    setCfg((c) => (c ? { ...c, topup: { ...c.topup, ...p } } : c))
  }
  function patchService(p: Partial<AdminConfig['service']>) {
    setCfg((c) => (c ? { ...c, service: { ...c.service, ...p } } : c))
  }
  function setPkg(i: number, field: 'amount' | 'bonusPct', v: number) {
    setCfg((c) => {
      if (!c) return c
      const packages = c.topup.packages.map((p, idx) =>
        idx === i ? { ...p, [field]: v } : p,
      )
      return { ...c, topup: { ...c.topup, packages } }
    })
  }
  function addPkg() {
    patchTopup({ packages: [...(cfg?.topup.packages ?? []), { amount: 100, bonusPct: 0 }] })
  }
  function removePkg(i: number) {
    patchTopup({ packages: cfg!.topup.packages.filter((_, idx) => idx !== i) })
  }

  // Upload the SabaiHor receiving QR, then auto-read the PromptPay ID from it —
  // the same flow owners use for their payment QR in the bill template.
  async function handleQrUpload(file: File) {
    try {
      const raw = await fileToDataUrl(file)
      const resized = await resizeImage(raw, 300, 300)
      const pp = await extractPromptPayFromDataUrl(resized).catch(() => null)
      patchTopup({
        receivingQrDataUrl: resized,
        ...(pp ? { receivingPromptPayId: pp.value } : {}),
      })
      if (pp) message.success(`อ่านพร้อมเพย์จาก QR แล้ว: ${pp.value}`)
      else message.warning('อ่าน QR ไม่ออก — กรอกพร้อมเพย์ ID ด้านล่างแทนได้')
    } catch {
      message.error('อัปโหลด QR ไม่สำเร็จ')
    }
  }

  async function save() {
    if (!cfg) return
    if (!cfg.topup.packages.length) {
      message.error('ต้องมีอย่างน้อย 1 แพ็กเกจ')
      return
    }
    setSaving(true)
    try {
      const saved = await adminApi.saveConfig({
        topup: {
          receivingPromptPayId: cfg.topup.receivingPromptPayId,
          receivingName: cfg.topup.receivingName,
          receivingQrDataUrl: cfg.topup.receivingQrDataUrl,
          packages: cfg.topup.packages,
        },
        service: cfg.service,
      })
      setCfg(saved)
      message.success('บันทึกการตั้งค่าแล้ว')
    } catch (e) {
      message.error((e as { message?: string }).message ?? 'บันทึกไม่สำเร็จ')
    } finally {
      setSaving(false)
    }
  }

  if (loading || !cfg) {
    return (
      <Card className="!rounded-xl">
        <Skeleton active />
      </Card>
    )
  }

  return (
    <div className="space-y-4 pb-20">
      <h1 className="text-xl font-semibold text-slate-800">ตั้งค่าระบบ</h1>

      <Card
        className="!rounded-xl"
        title={
          <span className="flex items-center gap-2">
            <BankOutlined className="text-[#1e5a8a]" /> บัญชีรับเงิน (พร้อมเพย์)
          </span>
        }
      >
        <p className="mb-4 text-sm text-slate-500">
          อัปโหลด QR พร้อมเพย์ของ SabaiHor แล้วระบบจะอ่านพร้อมเพย์ ID ให้อัตโนมัติ —
          เจ้าของหอจะเห็น QR นี้บนหน้าเติมเครดิต และสลิปจะถูกตรวจว่าเงินเข้าบัญชีนี้
          {!cfg.slipVerifyOn && (
            <span className="ml-1 text-amber-600">
              (ยังไม่ได้ตั้งค่า EasySlip API — การตรวจสลิปอัตโนมัติปิดอยู่)
            </span>
          )}
        </p>

        <div className="mb-4 flex items-center gap-4">
          {cfg.topup.receivingQrDataUrl ? (
            <img
              src={cfg.topup.receivingQrDataUrl}
              alt="QR พร้อมเพย์"
              className="h-24 w-24 rounded-lg border border-slate-200 object-contain"
            />
          ) : (
            <div className="flex h-24 w-24 items-center justify-center rounded-lg border border-dashed border-slate-300 text-slate-300">
              <BankOutlined style={{ fontSize: 28 }} />
            </div>
          )}
          <div className="space-y-2">
            <Upload
              accept="image/*"
              showUploadList={false}
              beforeUpload={(file) => {
                void handleQrUpload(file as unknown as File)
                return false
              }}
            >
              <Button icon={<UploadOutlined />} size="small">
                {cfg.topup.receivingQrDataUrl ? 'เปลี่ยน QR' : 'อัปโหลด QR พร้อมเพย์'}
              </Button>
            </Upload>
            {cfg.topup.receivingQrDataUrl && (
              <Button
                size="small"
                type="text"
                danger
                onClick={() =>
                  patchTopup({ receivingQrDataUrl: '', receivingPromptPayId: '' })
                }
              >
                ลบ QR
              </Button>
            )}
          </div>
        </div>

        <div className="grid gap-4 sm:grid-cols-2">
          <label className="text-sm text-slate-600">
            พร้อมเพย์ ID (อ่านจาก QR หรือกรอกเอง)
            <Input
              className="mt-1.5"
              value={cfg.topup.receivingPromptPayId}
              onChange={(e) => patchTopup({ receivingPromptPayId: e.target.value })}
              placeholder="0891234567"
            />
          </label>
          <label className="text-sm text-slate-600">
            ชื่อบัญชี
            <Input
              className="mt-1.5"
              value={cfg.topup.receivingName}
              onChange={(e) => patchTopup({ receivingName: e.target.value })}
              placeholder="บจก. สบายหอ"
            />
          </label>
        </div>
      </Card>

      <Card
        className="!rounded-xl"
        title={
          <span className="flex items-center gap-2">
            <PlusOutlined className="text-[#1e5a8a]" /> แพ็กเกจเครดิต
          </span>
        }
        extra={
          <Button size="small" icon={<PlusOutlined />} onClick={addPkg}>
            เพิ่มแพ็กเกจ
          </Button>
        }
      >
        <p className="mb-3 text-sm text-slate-500">1 บาท = 1 เครดิต + โบนัส % ต่อแพ็กเกจ</p>
        <div className="space-y-2">
          <div className="grid grid-cols-[1fr_1fr_1fr_40px] gap-2 px-1 text-xs text-slate-400">
            <span>ราคา (บาท)</span>
            <span>โบนัส %</span>
            <span>ได้รับเครดิต</span>
            <span />
          </div>
          {cfg.topup.packages.map((p, i) => (
            <div key={i} className="grid grid-cols-[1fr_1fr_1fr_40px] items-center gap-2">
              <InputNumber
                className="w-full"
                min={1}
                value={p.amount}
                onChange={(v) => setPkg(i, 'amount', Number(v) || 0)}
              />
              <InputNumber
                className="w-full"
                min={0}
                max={100}
                value={p.bonusPct}
                onChange={(v) => setPkg(i, 'bonusPct', Number(v) || 0)}
              />
              <span className="font-medium text-slate-700">
                {nf.format(packageCredits(p))}
              </span>
              <Button
                type="text"
                danger
                icon={<DeleteOutlined />}
                aria-label="ลบ"
                onClick={() => removePkg(i)}
              />
            </div>
          ))}
        </div>
      </Card>

      <Card
        className="!rounded-xl"
        title={
          <span className="flex items-center gap-2">
            <SlidersOutlined className="text-[#1e5a8a]" /> อัตราค่าบริการ (เครดิต)
          </span>
        }
      >
        <p className="mb-4 text-sm text-slate-500">จำนวนเครดิตที่หักเมื่อใช้แต่ละบริการ</p>
        <div className="space-y-3">
          {[
            { key: 'billCharge', label: 'ออกบิล (ต่อห้อง/เดือน)' },
            { key: 'lineSendCharge', label: 'ส่งบิลผ่าน LINE' },
            { key: 'lineSendVerifiedCharge', label: 'ส่ง LINE + ตรวจสลิปอัตโนมัติ' },
          ].map((row) => (
            <div key={row.key} className="flex items-center justify-between gap-3">
              <span className="text-sm text-slate-700">{row.label}</span>
              <InputNumber
                className="w-24"
                min={0}
                max={100}
                value={cfg.service[row.key as keyof AdminConfig['service']]}
                onChange={(v) =>
                  patchService({ [row.key]: Number(v) || 0 } as Partial<
                    AdminConfig['service']
                  >)
                }
              />
            </div>
          ))}
        </div>
      </Card>

      <Card
        className="!rounded-xl"
        title={
          <span className="flex items-center gap-2">
            <SlidersOutlined className="text-[#1e5a8a]" /> เครดิตฟรีสำหรับสมาชิกใหม่
          </span>
        }
      >
        <p className="mb-4 text-sm text-slate-500">
          เครดิตแถมเมื่อสมัครสมาชิกใหม่ (แยกจากเครดิตที่เติมเงิน) — จะหมดอายุตามจำนวนวันที่กำหนด
        </p>
        <div className="space-y-3">
          <div className="flex items-center justify-between gap-3">
            <span className="text-sm text-slate-700">เครดิตฟรีเมื่อสมัคร</span>
            <InputNumber
              className="w-32"
              min={0}
              max={100000}
              value={cfg.service.freeCredits}
              onChange={(v) => patchService({ freeCredits: Number(v) || 0 })}
            />
          </div>
          <div className="flex items-center justify-between gap-3">
            <span className="text-sm text-slate-700">อายุเครดิตฟรี (วัน, 0 = ไม่หมดอายุ)</span>
            <InputNumber
              className="w-32"
              min={0}
              max={3650}
              value={cfg.service.freeCreditsValidDays}
              onChange={(v) => patchService({ freeCreditsValidDays: Number(v) || 0 })}
            />
          </div>
        </div>
      </Card>

      <div className="flex justify-end">
        <Button
          type="primary"
          size="large"
          icon={<SaveOutlined />}
          loading={saving}
          onClick={save}
        >
          บันทึกการตั้งค่า
        </Button>
      </div>
    </div>
  )
}
