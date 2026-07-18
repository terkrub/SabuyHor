import { App as AntApp, Button, Checkbox, Form, Input, Modal } from 'antd'
import { useState, type MouseEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { AuthLayout } from '../components/AuthLayout'
import { LegalMarkdown } from '../components/LegalMarkdown'
import { OtpStep } from '../components/OtpStep'
import privacyMd from '../content/legal/privacy-th.md?raw'
import termsMd from '../content/legal/terms-th.md?raw'
import type { ApiError } from '../lib/api'
import { registerRequest, registerVerify } from '../lib/auth'
import { isLikelyThaiMobile } from '../lib/phone'

type RegisterValues = {
  fullName: string
  phone: string
  password: string
  confirm: string
  acceptTerms: boolean
}

export function RegisterPage() {
  const navigate = useNavigate()
  const { message } = AntApp.useApp()
  const [loading, setLoading] = useState(false)
  const [legalDoc, setLegalDoc] = useState<'terms' | 'privacy' | null>(null)
  // Two-phase: collect details → send OTP → verify OTP → account created.
  const [phase, setPhase] = useState<'form' | 'otp'>('form')
  const [pending, setPending] = useState<RegisterValues | null>(null)
  const [sentPhone, setSentPhone] = useState('')
  const [code, setCode] = useState('')

  const openDoc = (doc: 'terms' | 'privacy') => (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey) return
    e.preventDefault()
    e.stopPropagation()
    setLegalDoc(doc)
  }

  // Phase 1 — validate + send OTP.
  async function onSubmitDetails(values: RegisterValues) {
    setLoading(true)
    try {
      const res = await registerRequest({
        fullName: values.fullName,
        phone: values.phone,
        password: values.password,
      })
      setPending(values)
      setSentPhone(res.phone ?? values.phone)
      setCode('')
      setPhase('otp')
      message.success('ส่งรหัส OTP ไปยังเบอร์ของคุณแล้ว')
    } catch (err) {
      message.error((err as ApiError)?.message ?? 'ส่งรหัส OTP ไม่สำเร็จ')
    } finally {
      setLoading(false)
    }
  }

  // Phase 2 — verify OTP → creates the account + logs in.
  async function onVerify(otp?: string) {
    const otpCode = (otp ?? code).trim()
    if (otpCode.length < 6) {
      message.warning('กรุณากรอกรหัส OTP ให้ครบ 6 หลัก')
      return
    }
    setLoading(true)
    try {
      const user = await registerVerify({ phone: sentPhone, code: otpCode })
      message.success(`สร้างบัญชีสำเร็จ ยินดีต้อนรับคุณ ${user.fullName}`)
      navigate('/', { replace: true })
    } catch (err) {
      message.error((err as ApiError)?.message ?? 'ยืนยัน OTP ไม่สำเร็จ')
    } finally {
      setLoading(false)
    }
  }

  async function resendOtp() {
    if (!pending) return
    await registerRequest({
      fullName: pending.fullName,
      phone: pending.phone,
      password: pending.password,
    })
    message.success('ส่งรหัส OTP ใหม่แล้ว')
  }

  return (
    <AuthLayout
      title={phase === 'form' ? 'สมัครสมาชิก' : 'ยืนยันเบอร์โทรศัพท์'}
      subtitle={
        phase === 'form'
          ? 'สร้างบัญชีเพื่อเริ่มจัดการหอพักของคุณ'
          : 'กรอกรหัส OTP ที่ส่งไปยัง SMS ของคุณ'
      }
      footer={
        phase === 'form' ? (
          <div className="text-center text-slate-600">
            มีบัญชีแล้ว?{' '}
            <Link
              to="/login"
              className="font-semibold text-[#1e5a8a] no-underline hover:text-[#0f766e]"
            >
              เข้าสู่ระบบ
            </Link>
          </div>
        ) : (
          <div className="text-center">
            <Button
              type="link"
              onClick={() => {
                setPhase('form')
                setCode('')
              }}
            >
              ← แก้ไขข้อมูล
            </Button>
          </div>
        )
      }
    >
      {phase === 'form' ? (
        <Form<RegisterValues>
          layout="vertical"
          requiredMark={false}
          onFinish={onSubmitDetails}
          autoComplete="off"
          initialValues={{ acceptTerms: false, ...pending }}
        >
          <Form.Item
            name="fullName"
            label="ชื่อ-นามสกุล"
            rules={[{ required: true, message: 'กรุณากรอกชื่อ-นามสกุล' }]}
          >
            <Input size="large" placeholder="เช่น สมชาย ใจดี" />
          </Form.Item>
          <Form.Item
            name="phone"
            label="เบอร์โทรศัพท์"
            rules={[
              { required: true, message: 'กรุณากรอกเบอร์โทรศัพท์' },
              {
                validator: (_, v) =>
                  !v || isLikelyThaiMobile(v)
                    ? Promise.resolve()
                    : Promise.reject(new Error('รูปแบบเบอร์โทรศัพท์ไม่ถูกต้อง')),
              },
            ]}
          >
            <Input size="large" inputMode="tel" placeholder="0891234567" />
          </Form.Item>
          <Form.Item
            name="password"
            label="รหัสผ่าน"
            rules={[
              { required: true, message: 'กรุณาตั้งรหัสผ่าน' },
              { min: 8, message: 'รหัสผ่านต้องมีอย่างน้อย 8 ตัวอักษร' },
            ]}
            hasFeedback
          >
            <Input.Password size="large" placeholder="อย่างน้อย 8 ตัวอักษร" />
          </Form.Item>
          <Form.Item
            name="confirm"
            label="ยืนยันรหัสผ่าน"
            dependencies={['password']}
            hasFeedback
            rules={[
              { required: true, message: 'กรุณายืนยันรหัสผ่าน' },
              ({ getFieldValue }) => ({
                validator(_, value) {
                  if (!value || getFieldValue('password') === value) {
                    return Promise.resolve()
                  }
                  return Promise.reject(new Error('รหัสผ่านไม่ตรงกัน กรุณาลองใหม่'))
                },
              }),
            ]}
          >
            <Input.Password size="large" placeholder="กรอกรหัสผ่านอีกครั้ง" />
          </Form.Item>
          <Form.Item
            name="acceptTerms"
            valuePropName="checked"
            rules={[
              {
                validator: (_, value) =>
                  value
                    ? Promise.resolve()
                    : Promise.reject(
                        new Error('กรุณายอมรับเงื่อนไขการให้บริการและนโยบายความเป็นส่วนตัว'),
                      ),
              },
            ]}
          >
            <Checkbox>
              ข้าพเจ้าได้อ่านและยอมรับ{' '}
              <a
                href="/terms"
                onClick={openDoc('terms')}
                className="font-medium text-[#1e5a8a] underline"
              >
                เงื่อนไขการให้บริการ
              </a>{' '}
              (รวมข้อตกลงการประมวลผลข้อมูลส่วนบุคคล) และรับทราบ{' '}
              <a
                href="/privacy"
                onClick={openDoc('privacy')}
                className="font-medium text-[#1e5a8a] underline"
              >
                นโยบายความเป็นส่วนตัว
              </a>
            </Checkbox>
          </Form.Item>
          <Form.Item className="!mb-0 !mt-2">
            <Button type="primary" htmlType="submit" size="large" block loading={loading}>
              รับรหัส OTP
            </Button>
          </Form.Item>
        </Form>
      ) : (
        <div className="space-y-5">
          <OtpStep
            phone={sentPhone}
            code={code}
            onChange={setCode}
            onResend={resendOtp}
            onComplete={(v) => void onVerify(v)}
          />
          <Button
            type="primary"
            size="large"
            block
            loading={loading}
            onClick={() => void onVerify()}
          >
            ยืนยันและสร้างบัญชี
          </Button>
        </div>
      )}

      <Modal
        open={legalDoc !== null}
        onCancel={() => setLegalDoc(null)}
        title={legalDoc === 'terms' ? 'เงื่อนไขการให้บริการ' : 'นโยบายความเป็นส่วนตัว'}
        width={760}
        footer={[
          <Button key="ok" type="primary" onClick={() => setLegalDoc(null)}>
            ปิด
          </Button>,
        ]}
        styles={{ body: { maxHeight: '68vh', overflowY: 'auto' } }}
      >
        {legalDoc && <LegalMarkdown markdown={legalDoc === 'terms' ? termsMd : privacyMd} />}
      </Modal>
    </AuthLayout>
  )
}
