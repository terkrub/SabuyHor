import { App as AntApp, Button, Checkbox, Input, Result, Spin } from 'antd'
import { DownloadOutlined } from '@ant-design/icons'
import { useEffect, useMemo, useState } from 'react'
import { useParams } from 'react-router-dom'
import { LeaseContractView } from '../components/LeaseContractView'
import { LeasePdfViewer } from '../components/LeasePdfViewer'
import { SignaturePad } from '../components/SignaturePad'
import {
  leaseAutofillValue,
  publicLeaseApi,
  type LeaseContract,
  type LeaseSignatureField,
} from '../lib/leaseContract'
import { downloadSignedLeasePdf } from '../lib/leaseSignedPdf'

// Public signing page reached via the LINE flex button (/sign/:token).
// No JWT — auth is the HMAC-signed token in the URL. Mobile-first: the
// typical visitor is a tenant inside LINE's in-app browser.
export function PublicLeaseSignPage() {
  const { token = '' } = useParams<{ token: string }>()
  const { message } = AntApp.useApp()

  const [contract, setContract] = useState<LeaseContract | null>(null)
  const [consentText, setConsentText] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)

  const [signature, setSignature] = useState('')
  const [consented, setConsented] = useState(false)
  const [signing, setSigning] = useState(false)
  const [justSigned, setJustSigned] = useState(false)
  // Tenant-typed values for `input` fields (fieldId → value).
  const [inputValues, setInputValues] = useState<Record<string, string>>({})

  // Fields the tenant must fill on this PDF-mode contract.
  const inputFields: LeaseSignatureField[] = useMemo(
    () =>
      (contract?.pdfSnapshot?.signatureFields ?? []).filter(
        (f) => (f.type ?? 'signature') === 'input',
      ),
    [contract],
  )

  // What each field shows in the live viewer: autofill from contract data,
  // input from what the tenant is typing right now.
  const liveFieldTexts: Record<string, string> = useMemo(() => {
    const out: Record<string, string> = {}
    for (const f of contract?.pdfSnapshot?.signatureFields ?? []) {
      const type = f.type ?? 'signature'
      if (type === 'autofill') {
        const v = leaseAutofillValue(contract as LeaseContract, f.variable)
        if (v) out[f.id] = v
      } else if (type === 'input') {
        const v = (inputValues[f.id] ?? contract?.fieldValues?.[f.id] ?? '').trim()
        if (v) out[f.id] = v
      }
    }
    return out
  }, [contract, inputValues])

  async function refetch() {
    const res = await publicLeaseApi.fetch(token)
    setContract(res.contract)
    setConsentText(res.consentText)
  }

  useEffect(() => {
    if (!token) return
    let alive = true
    setLoading(true)
    publicLeaseApi
      .fetch(token)
      .then((res) => {
        if (!alive) return
        setContract(res.contract)
        setConsentText(res.consentText)
      })
      .catch((err: any) => {
        if (alive) setError(err?.message ?? 'ลิงก์ไม่ถูกต้องหรือหมดอายุ')
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [token])

  const missingInput = inputFields.find((f) => !(inputValues[f.id] ?? '').trim())

  async function handleSign() {
    if (missingInput) {
      void message.warning(`กรุณากรอก "${missingInput.label}" ก่อนเซ็น`)
      return
    }
    if (!signature) {
      void message.warning('กรุณาเซ็นลายมือชื่อก่อน')
      return
    }
    if (!consented) {
      void message.warning('กรุณายอมรับเงื่อนไขก่อนเซ็นสัญญา')
      return
    }
    setSigning(true)
    try {
      const fieldValues: Record<string, string> = {}
      for (const f of inputFields) fieldValues[f.id] = (inputValues[f.id] ?? '').trim()
      const res = await publicLeaseApi.sign(token, {
        signatureDataUrl: signature,
        consentAccepted: true,
        fieldValues,
      })
      setContract(res.contract)
      setJustSigned(true)
      window.scrollTo({ top: 0, behavior: 'smooth' })
    } catch (err: any) {
      if (err?.code === 'already_signed' || err?.code === 'contract_cancelled') {
        // Someone beat us (double-tap, second device) or the owner cancelled —
        // refresh to show the real state instead of a dead-end error.
        void message.info(err.message)
        void refetch()
      } else {
        void message.error(err?.message ?? 'บันทึกลายเซ็นไม่สำเร็จ')
      }
    } finally {
      setSigning(false)
    }
  }

  if (loading) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <Spin size="large" />
      </div>
    )
  }

  if (error || !contract) {
    return (
      <Result
        status="error"
        title="ไม่สามารถเปิดสัญญาได้"
        subTitle={error ?? 'ลิงก์ไม่ถูกต้องหรือหมดอายุ กรุณาติดต่อผู้ดูแลหอพักเพื่อขอลิงก์ใหม่'}
      />
    )
  }

  const canSign = contract.status === 'sent'
  const signed = contract.status === 'signed'
  const cancelled = contract.status === 'cancelled'
  const isPdf =
    contract.mode === 'pdf' || !!contract.pdfSnapshot?.pdfDataUrl

  return (
    <div className="min-h-screen bg-slate-100 pb-8">
      {/* Status banner */}
      {(signed || cancelled) && (
        <div
          className={`px-4 py-3 text-center text-sm font-medium ${
            signed ? 'bg-emerald-600 text-white' : 'bg-slate-500 text-white'
          }`}
        >
          {signed
            ? justSigned
              ? '✅ เซ็นสัญญาเรียบร้อยแล้ว ขอบคุณค่ะ — เก็บหน้านี้ไว้เป็นหลักฐานได้'
              : '✅ สัญญาฉบับนี้เซ็นเรียบร้อยแล้ว'
            : 'สัญญาฉบับนี้ถูกยกเลิกแล้ว กรุณาติดต่อผู้ดูแลหอพัก'}
        </div>
      )}

      {/* The contract document */}
      <div className="px-2 sm:px-4">
        {isPdf && contract.pdfSnapshot?.pdfDataUrl ? (
          <div className="mx-auto mt-3 w-full max-w-[820px]">
            <LeasePdfViewer
              pdfDataUrl={contract.pdfSnapshot.pdfDataUrl}
              fields={contract.pdfSnapshot.signatureFields ?? []}
              tenantSignatureDataUrl={signed ? contract.tenantSignatureDataUrl : undefined}
              ownerSignatureDataUrl={contract.headerSnapshot.ownerSignatureDataUrl}
              fieldTexts={liveFieldTexts}
              showPlaceholders={!signed}
            />
            {signed && (
              <div className="mb-4 text-center">
                <Button
                  icon={<DownloadOutlined />}
                  onClick={() => {
                    void downloadSignedLeasePdf(contract).catch((e: any) =>
                      message.error(e?.message ?? 'ดาวน์โหลดไม่สำเร็จ'),
                    )
                  }}
                >
                  ดาวน์โหลด PDF ที่เซ็นแล้ว
                </Button>
              </div>
            )}
          </div>
        ) : (
          <LeaseContractView contract={contract} />
        )}
      </div>

      {/* Sign action card */}
      {canSign && (
        <div className="mx-auto mt-2 w-full max-w-[210mm] px-2 sm:px-0">
          <div className="rounded-xl border border-emerald-200 bg-white p-4 shadow-lg">
            {inputFields.length > 0 && (
              <div className="mb-4 rounded-lg border border-violet-200 bg-violet-50/40 p-3">
                <div className="mb-2 text-sm font-semibold text-slate-800">
                  📝 กรอกข้อมูลของคุณ
                </div>
                <div className="space-y-2">
                  {inputFields.map((f) => (
                    <div key={f.id}>
                      <div className="mb-0.5 text-xs text-slate-500">
                        {f.label} <span className="text-rose-500">*</span>
                      </div>
                      <Input
                        value={inputValues[f.id] ?? ''}
                        placeholder={f.label}
                        onChange={(e) =>
                          setInputValues((prev) => ({ ...prev, [f.id]: e.target.value }))
                        }
                      />
                    </div>
                  ))}
                </div>
                <div className="mt-2 text-[11px] text-slate-400">
                  ข้อมูลนี้จะถูกเติมลงในสัญญา PDF ด้านบนตามช่องที่กำหนดไว้
                </div>
              </div>
            )}
            <div className="mb-2 text-base font-semibold text-slate-800">
              ✍️ ลงลายมือชื่อผู้เช่า
            </div>
            <div className="mb-3 text-xs leading-relaxed text-slate-500">
              อ่านสัญญาด้านบนให้ครบถ้วน แล้วเซ็นชื่อในกรอบด้านล่างด้วยนิ้วมือ
            </div>
            <SignaturePad onChange={setSignature} />
            <div className="mt-3">
              <Checkbox checked={consented} onChange={(e) => setConsented(e.target.checked)}>
                <span className="text-xs leading-relaxed text-slate-600">{consentText}</span>
              </Checkbox>
            </div>
            <Button
              type="primary"
              size="large"
              block
              className="mt-4"
              style={{ background: '#0f766e' }}
              disabled={!signature || !consented || !!missingInput}
              loading={signing}
              onClick={() => void handleSign()}
            >
              ยืนยันการเซ็นสัญญา
            </Button>
          </div>
        </div>
      )}
    </div>
  )
}
