import {
  CheckCircleFilled,
  CloudUploadOutlined,
  CrownFilled,
  InboxOutlined,
  SafetyCertificateOutlined,
  ThunderboltFilled,
  ThunderboltOutlined,
} from '@ant-design/icons'
import { App as AntApp, Button, Card, Skeleton, Upload } from 'antd'
import { useEffect, useState } from 'react'
import { useAuthCtx } from '../lib/layoutCtx'
import {
  credits as creditsApi,
  type CreditTransaction,
  type TopupOptions,
  type TopupPackage,
  type TopupQR,
  type TopupResult,
} from '../lib/credits'
import { useServiceRates } from '../lib/serviceRates'

const { Dragger } = Upload

const nf = new Intl.NumberFormat('th-TH')

type Phase = 'idle' | 'verifying' | 'success'

export function TopupPage() {
  const { user, reloadUser } = useAuthCtx()
  const rates = useServiceRates()
  const { message } = AntApp.useApp()

  const [options, setOptions] = useState<TopupOptions | null>(null)
  const [history, setHistory] = useState<CreditTransaction[] | null>(null)
  const [selected, setSelected] = useState<number | null>(null)
  const [imageDataUrl, setImageDataUrl] = useState<string | null>(null)
  const [phase, setPhase] = useState<Phase>('idle')
  const [result, setResult] = useState<TopupResult | null>(null)

  useEffect(() => {
    let alive = true
    creditsApi
      .topupOptions()
      .then((o) => alive && setOptions(o))
      .catch(() => alive && void message.error('โหลดแพ็กเกจไม่สำเร็จ'))
    creditsApi
      .history(50)
      .then((items) => alive && setHistory(items.filter((t) => t.type === 'topup')))
      .catch(() => alive && setHistory([]))
    return () => {
      alive = false
    }
  }, [message])

  const pkgs = options?.packages ?? []
  const selectedPkg = pkgs.find((p) => p.amount === selected) ?? null

  // PromptPay QR carrying the CHOSEN amount. The static QR the admin uploads
  // has no amount in it, so the payer has to type the number themselves —
  // the easiest way to mistype a top-up and land in the wrong-amount rejection.
  // Falls back to the static QR if generation fails, so paying is never blocked.
  const [amountQR, setAmountQR] = useState<TopupQR | null>(null)
  const [qrFailed, setQrFailed] = useState(false)
  useEffect(() => {
    if (!selectedPkg) {
      setAmountQR(null)
      setQrFailed(false)
      return
    }
    let alive = true
    setAmountQR(null)
    setQrFailed(false)
    creditsApi
      .topupQR(selectedPkg.amount)
      .then((qr) => {
        if (alive) setAmountQR(qr)
      })
      .catch(() => {
        if (alive) setQrFailed(true)
      })
    return () => {
      alive = false
    }
  }, [selectedPkg?.amount])
  // The highest-value package gets the crown.
  const bestAmount = pkgs.reduce((m, p) => Math.max(m, p.amount), 0)

  function pick(p: TopupPackage) {
    setSelected(p.amount)
    setPhase('idle')
    setResult(null)
    // Scroll the pay panel into view on small screens.
    requestAnimationFrame(() => {
      document.getElementById('topup-pay')?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
    })
  }

  function handleFile(file: File) {
    if (!file.type.startsWith('image/')) {
      void message.error('รองรับเฉพาะไฟล์รูปภาพ (PNG/JPEG)')
      return Upload.LIST_IGNORE
    }
    const reader = new FileReader()
    reader.onload = () => setImageDataUrl(reader.result as string)
    reader.onerror = () => void message.error('อ่านไฟล์ไม่สำเร็จ')
    reader.readAsDataURL(file)
    return false // never auto-upload; we POST the data URL ourselves
  }

  async function handleSubmit() {
    if (!selectedPkg || !imageDataUrl) return
    setPhase('verifying')
    try {
      const res = await creditsApi.submitTopupSlip(selectedPkg.amount, imageDataUrl)
      setResult(res)
      setPhase('success')
      reloadUser()
      creditsApi.history(50).then((items) => setHistory(items.filter((t) => t.type === 'topup')))
    } catch (err) {
      setPhase('idle')
      void message.error((err as { message?: string }).message ?? 'เติมเครดิตไม่สำเร็จ')
    }
  }

  function reset() {
    setSelected(null)
    setImageDataUrl(null)
    setResult(null)
    setPhase('idle')
  }

  return (
    <div className="mx-auto max-w-4xl space-y-6">
      {/* ── Balance hero ─────────────────────────────────────────────── */}
      <div className="relative overflow-hidden rounded-2xl bg-gradient-to-br from-[#0e3052] to-[#1e5a8a] p-6 text-white shadow-sm sm:p-8">
        <div className="absolute -right-8 -top-10 text-[#e9b949]/15">
          <ThunderboltFilled style={{ fontSize: 200 }} />
        </div>
        <div className="relative">
          <div className="text-xs font-medium uppercase tracking-[0.18em] text-[#aebfd2]">
            เครดิตคงเหลือ
          </div>
          <div className="mt-1 flex items-end gap-2">
            <ThunderboltFilled className="mb-1.5 text-[#e9b949]" />
            <span className="font-display tnum text-4xl font-semibold leading-none sm:text-5xl">
              {nf.format(user.credits)}
            </span>
            <span className="mb-1 text-sm text-[#aebfd2]">เครดิต</span>
          </div>
          {(user.freeCredits ?? 0) > 0 && (
            <div className="mt-2 inline-flex items-center gap-1.5 rounded-full bg-white/10 px-3 py-1 text-xs text-[#ffe9a8]">
              <span>
                รวมเครดิตฟรี {nf.format(user.freeCredits ?? 0)} เครดิต
              </span>
              {user.freeCreditsExpireAt && (
                <span className="text-[#cdd9e6]">
                  · หมดอายุ{' '}
                  {new Date(user.freeCreditsExpireAt).toLocaleDateString('th-TH', {
                    day: 'numeric',
                    month: 'short',
                    year: 'numeric',
                  })}
                </span>
              )}
            </div>
          )}
          <div className="mt-3 text-sm text-[#cdd9e6]">
            ออกบิล {rates.billCharge} เครดิต/ห้อง · ส่งบิลทาง LINE{' '}
            {rates.lineSendCharge} เครดิต/ใบ
          </div>
        </div>
      </div>

      {/* ── Package ladder ───────────────────────────────────────────── */}
      <div>
        <h2 className="font-display mb-1 text-lg font-semibold text-slate-800">
          เลือกแพ็กเกจ
        </h2>
        <p className="mb-3 text-sm text-slate-500">
          เติมมาก ได้โบนัสมาก — ยิ่งแพ็กเกจใหญ่ ยิ่งคุ้ม
        </p>
        {!options ? (
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            {[0, 1, 2, 3].map((i) => (
              <Card key={i} className="border-slate-200">
                <Skeleton active paragraph={{ rows: 2 }} />
              </Card>
            ))}
          </div>
        ) : (
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            {pkgs.map((p) => {
              const active = selected === p.amount
              const best = p.amount === bestAmount
              return (
                <button
                  key={p.amount}
                  type="button"
                  onClick={() => pick(p)}
                  className={[
                    'sbh-focus group relative overflow-hidden rounded-2xl border p-4 text-left transition-all',
                    active
                      ? 'border-[#e9b949] bg-[#fffaf0] shadow-md ring-2 ring-[#e9b949]'
                      : 'border-slate-200 bg-white hover:border-[#e9b949]/60 hover:shadow-sm',
                  ].join(' ')}
                >
                  {best && (
                    <span className="absolute right-0 top-0 inline-flex items-center gap-1 rounded-bl-lg bg-[#e9b949] px-2 py-0.5 text-[11px] font-semibold text-[#0e3052]">
                      <CrownFilled /> คุ้มสุด
                    </span>
                  )}
                  <div className="flex items-baseline gap-1.5">
                    <ThunderboltFilled className="text-[#e9b949]" />
                    <span className="font-display tnum text-2xl font-bold text-slate-800">
                      {nf.format(p.credits)}
                    </span>
                  </div>
                  <div className="text-xs text-slate-400">เครดิต</div>
                  <div className="mt-3 flex items-center justify-between">
                    <span className="font-display text-base font-semibold text-[#1e5a8a]">
                      ฿{nf.format(p.amount)}
                    </span>
                    {p.bonusPct > 0 ? (
                      <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-xs font-medium text-emerald-700">
                        +{p.bonusPct}% โบนัส
                      </span>
                    ) : (
                      <span className="text-xs text-slate-300">—</span>
                    )}
                  </div>
                </button>
              )
            })}
          </div>
        )}
      </div>

      {/* ── Pay & verify ─────────────────────────────────────────────── */}
      {selectedPkg && (
        <Card id="topup-pay" className="border-sky-900/10 shadow-sm">
          {phase === 'success' && result ? (
            <div className="py-6 text-center">
              <CheckCircleFilled className="text-5xl text-emerald-500" />
              <div className="font-display mt-3 text-2xl font-semibold text-slate-800">
                เติมเครดิตสำเร็จ
              </div>
              <div className="mt-1 inline-flex items-center gap-1.5 text-lg text-[#0f766e]">
                <ThunderboltFilled className="text-[#e9b949]" />
                <span className="font-display tnum font-bold">+{nf.format(result.added)}</span>
                <span className="text-slate-500">เครดิต</span>
                {result.bonus > 0 && (
                  <span className="ml-1 rounded-full bg-emerald-50 px-2 py-0.5 text-sm text-emerald-700">
                    รวมโบนัส {nf.format(result.bonus)}
                  </span>
                )}
              </div>
              <div className="mt-2 text-sm text-slate-500">
                ยอดคงเหลือใหม่ {nf.format(result.credits)} เครดิต
              </div>
              <div className="mt-5">
                <Button type="primary" size="large" onClick={reset}>
                  เติมเครดิตอีกครั้ง
                </Button>
              </div>
            </div>
          ) : (
            <div className="grid items-start gap-6 sm:grid-cols-2">
              {/* Step 1 — pay */}
              <div>
                <div className="mb-2 flex items-center gap-2">
                  <span className="flex h-6 w-6 items-center justify-center rounded-full bg-[#1e5a8a] text-xs font-semibold text-white">
                    1
                  </span>
                  <span className="font-medium text-slate-700">โอนเงินเข้าพร้อมเพย์</span>
                </div>
                <div className="rounded-xl border border-dashed border-slate-300 p-4">
                  {amountQR ? (
                    <div className="mb-3 flex flex-col items-center">
                      <img
                        src={amountQR.imageDataUrl}
                        alt={`PromptPay QR ฿${nf.format(amountQR.amount)}`}
                        className="h-40 w-40 rounded-lg border border-slate-200 object-contain"
                      />
                      <span className="mt-1.5 rounded-full bg-emerald-50 px-2.5 py-0.5 text-xs font-medium text-emerald-700">
                        ระบุยอด ฿{nf.format(amountQR.amount)} ในคิวอาร์แล้ว — สแกนแล้วกดยืนยันได้เลย
                      </span>
                    </div>
                  ) : options?.receivingQrDataUrl ? (
                    <div className="mb-3 flex flex-col items-center">
                      <img
                        src={options.receivingQrDataUrl}
                        alt="PromptPay QR"
                        className="h-40 w-40 rounded-lg border border-slate-200 object-contain"
                      />
                      <span className="mt-1.5 text-xs text-slate-400">
                        {qrFailed
                          ? 'สร้างคิวอาร์ระบุยอดไม่สำเร็จ — กรุณากรอกยอดเอง'
                          : 'กำลังสร้างคิวอาร์ระบุยอด…'}
                      </span>
                    </div>
                  ) : null}
                  <dl className="space-y-1.5 text-sm">
                    <div className="flex justify-between gap-2">
                      <dt className="text-slate-400">พร้อมเพย์</dt>
                      <dd className="font-display tnum font-semibold text-slate-800">
                        {options?.receivingPromptPayId || 'ยังไม่ได้ตั้งค่า'}
                      </dd>
                    </div>
                    <div className="flex justify-between gap-2">
                      <dt className="text-slate-400">ชื่อบัญชี</dt>
                      <dd className="font-medium text-slate-700">
                        {options?.receivingName || '—'}
                      </dd>
                    </div>
                    <div className="flex items-center justify-between gap-2 border-t border-slate-100 pt-2">
                      <dt className="text-slate-500">ยอดที่ต้องโอน</dt>
                      <dd className="font-display text-xl font-bold text-[#1e5a8a]">
                        ฿{nf.format(selectedPkg.amount)}
                      </dd>
                    </div>
                  </dl>
                  <p className="mt-2 text-xs text-slate-400">
                    โอนยอดให้ตรงเป๊ะ ระบบตรวจสอบยอดและบัญชีปลายทางอัตโนมัติ
                  </p>
                </div>
                {options && !options.available && (
                  <div className="mt-2 rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-700">
                    ระบบเติมเครดิตยังไม่เปิดให้บริการ (ผู้ดูแลยังไม่ได้ตั้งค่าบัญชีรับเงิน)
                  </div>
                )}
              </div>

              {/* Step 2 — upload slip */}
              <div>
                <div className="mb-2 flex items-center gap-2">
                  <span className="flex h-6 w-6 items-center justify-center rounded-full bg-[#1e5a8a] text-xs font-semibold text-white">
                    2
                  </span>
                  <span className="font-medium text-slate-700">อัปโหลดสลิป</span>
                </div>
                {imageDataUrl ? (
                  <div className="rounded-xl border border-slate-200 p-3">
                    <img
                      src={imageDataUrl}
                      alt="สลิป"
                      className="mx-auto max-h-56 rounded-lg object-contain"
                    />
                    <Button type="link" className="!mt-1 !px-0" onClick={() => setImageDataUrl(null)}>
                      เปลี่ยนสลิป
                    </Button>
                  </div>
                ) : (
                  <Dragger
                    accept="image/png,image/jpeg"
                    showUploadList={false}
                    beforeUpload={handleFile}
                    className="[&_.ant-upload-btn]:!py-3 [&_.ant-upload-drag]:!h-auto"
                  >
                    <div className="flex flex-col items-center gap-0.5">
                      <InboxOutlined className="text-2xl text-[#1e5a8a]" />
                      <span className="text-sm text-slate-600">ลากสลิปมาวาง หรือคลิกเพื่อเลือก</span>
                      <span className="text-xs text-slate-400">PNG / JPEG ที่มี QR ชัดเจน</span>
                    </div>
                  </Dragger>
                )}

                <Button
                  type="primary"
                  size="large"
                  block
                  icon={<CloudUploadOutlined />}
                  className="!mt-3"
                  disabled={!imageDataUrl || (options ? !options.available : false)}
                  loading={phase === 'verifying'}
                  onClick={handleSubmit}
                >
                  {phase === 'verifying' ? 'กำลังตรวจสอบสลิป…' : `ยืนยันเติม ${nf.format(selectedPkg.credits)} เครดิต`}
                </Button>
                <p className="mt-2 flex items-center justify-center gap-1.5 text-xs text-slate-400">
                  <SafetyCertificateOutlined /> ตรวจสอบสลิปอัตโนมัติด้วย EasySlip · สลิปใช้ได้ครั้งเดียว
                </p>
              </div>
            </div>
          )}
        </Card>
      )}

      {/* ── Recent top-ups ───────────────────────────────────────────── */}
      <Card
        className="border-sky-900/10 shadow-sm"
        title={<span className="font-semibold">ประวัติการเติมเครดิต</span>}
      >
        {history === null ? (
          <Skeleton active paragraph={{ rows: 3 }} />
        ) : history.length === 0 ? (
          <div className="py-6 text-center text-sm text-slate-400">
            <ThunderboltOutlined className="mb-1 block text-2xl text-slate-300" />
            ยังไม่มีประวัติการเติมเครดิต
          </div>
        ) : (
          <ul className="divide-y divide-slate-100">
            {history.map((t) => (
              <li key={t.id} className="flex items-center justify-between gap-3 py-2.5">
                <div className="min-w-0">
                  <div className="truncate text-sm text-slate-700">{t.reason || 'เติมเครดิต'}</div>
                  <div className="text-xs text-slate-400">
                    {new Date(t.createdAt).toLocaleDateString('th-TH', {
                      day: 'numeric',
                      month: 'short',
                      year: 'numeric',
                      hour: '2-digit',
                      minute: '2-digit',
                    })}
                  </div>
                </div>
                <div className="font-display tnum flex-shrink-0 font-semibold text-emerald-700">
                  +{nf.format(t.amount)}
                </div>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </div>
  )
}
