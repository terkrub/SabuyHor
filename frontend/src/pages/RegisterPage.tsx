import { App as AntApp, Button, Checkbox, Form, Input } from 'antd'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { AuthLayout } from '../components/AuthLayout'
import type { ApiError } from '../lib/api'
import { register } from '../lib/auth'

type RegisterValues = {
  fullName: string
  email: string
  password: string
  confirm: string
  acceptTerms: boolean
}

export function RegisterPage() {
  const navigate = useNavigate()
  const { message } = AntApp.useApp()
  const [loading, setLoading] = useState(false)

  async function onFinish(values: RegisterValues) {
    setLoading(true)
    try {
      const user = await register({
        fullName: values.fullName,
        email: values.email,
        password: values.password,
      })
      message.success(`สร้างบัญชีสำเร็จ ยินดีต้อนรับคุณ ${user.fullName}`)
      navigate('/', { replace: true })
    } catch (err) {
      const apiErr = err as ApiError
      message.error(apiErr?.message ?? 'สมัครสมาชิกไม่สำเร็จ')
    } finally {
      setLoading(false)
    }
  }

  return (
    <AuthLayout
      title="สมัครสมาชิก"
      subtitle="สร้างบัญชีเพื่อเริ่มจัดการหอพักของคุณ"
      footer={
        <div className="text-center text-slate-600">
          มีบัญชีแล้ว?{' '}
          <Link
            to="/login"
            className="font-semibold text-[#1e5a8a] no-underline hover:text-[#0f766e]"
          >
            เข้าสู่ระบบ
          </Link>
        </div>
      }
    >
      <Form<RegisterValues>
        layout="vertical"
        requiredMark={false}
        onFinish={onFinish}
        autoComplete="off"
        initialValues={{ acceptTerms: false }}
      >
        <Form.Item
          name="fullName"
          label="ชื่อ-นามสกุล"
          rules={[{ required: true, message: 'กรุณากรอกชื่อ-นามสกุล' }]}
        >
          <Input size="large" placeholder="เช่น สมชาย ใจดี" />
        </Form.Item>
        <Form.Item
          name="email"
          label="อีเมล"
          rules={[
            { required: true, message: 'กรุณากรอกอีเมล' },
            { type: 'email', message: 'รูปแบบอีเมลไม่ถูกต้อง' },
          ]}
        >
          <Input size="large" placeholder="you@example.com" />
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
                return Promise.reject(
                  new Error('รหัสผ่านไม่ตรงกัน กรุณาลองใหม่'),
                )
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
                      new Error('กรุณายอมรับเงื่อนไขการใช้งาน'),
                    ),
            },
          ]}
        >
          <Checkbox>
            ข้าพเจ้ายอมรับ{' '}
            <Button
              type="link"
              className="!inline !h-auto !p-0"
              htmlType="button"
            >
              เงื่อนไขการใช้งาน
            </Button>{' '}
            และ{' '}
            <Button
              type="link"
              className="!inline !h-auto !p-0"
              htmlType="button"
            >
              นโยบายความเป็นส่วนตัว
            </Button>
          </Checkbox>
        </Form.Item>
        <Form.Item className="!mb-0 !mt-2">
          <Button
            type="primary"
            htmlType="submit"
            size="large"
            block
            loading={loading}
          >
            สร้างบัญชี
          </Button>
        </Form.Item>
      </Form>
    </AuthLayout>
  )
}
