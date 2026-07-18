import { App as AntApp, Button, Form, Input } from 'antd'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { AuthLayout } from '../components/AuthLayout'
import { OtpStep } from '../components/OtpStep'
import type { ApiError } from '../lib/api'
import { passwordReset, passwordResetRequest } from '../lib/auth'
import { isLikelyThaiMobile } from '../lib/phone'

type ResetValues = { newPassword: string; confirm: string }

export function ForgotPasswordPage() {
  const navigate = useNavigate()
  const { message } = AntApp.useApp()
  const [loading, setLoading] = useState(false)
  const [phase, setPhase] = useState<'phone' | 'reset'>('phone')
  const [phone, setPhone] = useState('')
  const [code, setCode] = useState('')

  // Phase 1 — request a reset OTP. The server response is generic (it never
  // reveals whether the phone has an account), so we always advance to phase 2.
  async function onSubmitPhone(values: { phone: string }) {
    setLoading(true)
    try {
      await passwordResetRequest(values.phone)
      setPhone(values.phone)
      setCode('')
      setPhase('reset')
      message.success('หากเบอร์นี้มีบัญชีอยู่ ระบบได้ส่งรหัส OTP แล้ว')
    } catch (err) {
      message.error((err as ApiError)?.message ?? 'ขอรหัส OTP ไม่สำเร็จ')
    } finally {
      setLoading(false)
    }
  }

  // Phase 2 — verify OTP + set the new password.
  async function onReset(values: ResetValues) {
    if (code.trim().length < 6) {
      message.warning('กรุณากรอกรหัส OTP ให้ครบ 6 หลัก')
      return
    }
    setLoading(true)
    try {
      await passwordReset({ phone, code: code.trim(), newPassword: values.newPassword })
      message.success('ตั้งรหัสผ่านใหม่สำเร็จ กรุณาเข้าสู่ระบบ')
      navigate('/login', { replace: true })
    } catch (err) {
      message.error((err as ApiError)?.message ?? 'ตั้งรหัสผ่านใหม่ไม่สำเร็จ')
    } finally {
      setLoading(false)
    }
  }

  async function resendOtp() {
    await passwordResetRequest(phone)
    message.success('ส่งรหัส OTP ใหม่แล้ว')
  }

  return (
    <AuthLayout
      title="ลืมรหัสผ่าน"
      subtitle={
        phase === 'phone'
          ? 'กรอกเบอร์โทรศัพท์เพื่อรับรหัส OTP สำหรับตั้งรหัสผ่านใหม่'
          : 'กรอกรหัส OTP และตั้งรหัสผ่านใหม่'
      }
      footer={
        <div className="text-center text-slate-600">
          <Link
            to="/login"
            className="font-semibold text-[#1e5a8a] no-underline hover:text-[#0f766e]"
          >
            ← กลับไปหน้าเข้าสู่ระบบ
          </Link>
        </div>
      }
    >
      {phase === 'phone' ? (
        <Form
          layout="vertical"
          requiredMark={false}
          onFinish={onSubmitPhone}
          autoComplete="off"
        >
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
          <Form.Item className="!mb-0 !mt-2">
            <Button type="primary" htmlType="submit" size="large" block loading={loading}>
              รับรหัส OTP
            </Button>
          </Form.Item>
        </Form>
      ) : (
        <div className="space-y-5">
          <OtpStep phone={phone} code={code} onChange={setCode} onResend={resendOtp} />
          <Form layout="vertical" requiredMark={false} onFinish={onReset} autoComplete="off">
            <Form.Item
              name="newPassword"
              label="รหัสผ่านใหม่"
              rules={[
                { required: true, message: 'กรุณาตั้งรหัสผ่านใหม่' },
                { min: 8, message: 'รหัสผ่านต้องมีอย่างน้อย 8 ตัวอักษร' },
              ]}
              hasFeedback
            >
              <Input.Password size="large" placeholder="อย่างน้อย 8 ตัวอักษร" />
            </Form.Item>
            <Form.Item
              name="confirm"
              label="ยืนยันรหัสผ่านใหม่"
              dependencies={['newPassword']}
              hasFeedback
              rules={[
                { required: true, message: 'กรุณายืนยันรหัสผ่าน' },
                ({ getFieldValue }) => ({
                  validator(_, value) {
                    if (!value || getFieldValue('newPassword') === value) {
                      return Promise.resolve()
                    }
                    return Promise.reject(new Error('รหัสผ่านไม่ตรงกัน กรุณาลองใหม่'))
                  },
                }),
              ]}
            >
              <Input.Password size="large" placeholder="กรอกรหัสผ่านอีกครั้ง" />
            </Form.Item>
            <Form.Item className="!mb-0 !mt-2">
              <Button type="primary" htmlType="submit" size="large" block loading={loading}>
                ตั้งรหัสผ่านใหม่
              </Button>
            </Form.Item>
          </Form>
          <div className="text-center">
            <Button
              type="link"
              onClick={() => {
                setPhase('phone')
                setCode('')
              }}
            >
              ← เปลี่ยนเบอร์โทรศัพท์
            </Button>
          </div>
        </div>
      )}
    </AuthLayout>
  )
}
