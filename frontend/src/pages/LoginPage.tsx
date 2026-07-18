import { App as AntApp, Button, Checkbox, Flex, Form, Input } from 'antd'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { AuthLayout } from '../components/AuthLayout'
import type { ApiError } from '../lib/api'
import { login } from '../lib/auth'
import { isLikelyThaiMobile } from '../lib/phone'

type LoginValues = {
  phone: string
  password: string
  remember?: boolean
}

export function LoginPage() {
  const navigate = useNavigate()
  const { message } = AntApp.useApp()
  const [loading, setLoading] = useState(false)

  async function onFinish(values: LoginValues) {
    setLoading(true)
    try {
      const user = await login(values.phone, values.password)
      message.success(`ยินดีต้อนรับคุณ ${user.fullName}`)
      navigate('/', { replace: true })
    } catch (err) {
      const apiErr = err as ApiError
      message.error(apiErr?.message ?? 'เข้าสู่ระบบไม่สำเร็จ')
    } finally {
      setLoading(false)
    }
  }

  return (
    <AuthLayout
      title="เข้าสู่ระบบ"
      subtitle="จัดการหอพักและผู้เช่าของคุณได้ในที่เดียว"
      footer={
        <div className="text-center text-slate-600">
          ยังไม่มีบัญชี?{' '}
          <Link
            to="/register"
            className="font-semibold text-[#1e5a8a] no-underline hover:text-[#0f766e]"
          >
            สมัครสมาชิก
          </Link>
        </div>
      }
    >
      <Form<LoginValues>
        layout="vertical"
        requiredMark={false}
        onFinish={onFinish}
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
        <Form.Item
          name="password"
          label="รหัสผ่าน"
          rules={[{ required: true, message: 'กรุณากรอกรหัสผ่าน' }]}
        >
          <Input.Password size="large" placeholder="••••••••" />
        </Form.Item>
        <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
          <Form.Item name="remember" valuePropName="checked" noStyle>
            <Checkbox>จดจำการเข้าสู่ระบบ</Checkbox>
          </Form.Item>
          <Link
            to="/forgot-password"
            className="font-medium text-[#1e5a8a] no-underline hover:text-[#0f766e]"
          >
            ลืมรหัสผ่าน?
          </Link>
        </Flex>
        <Form.Item className="!mb-0 !mt-4">
          <Button
            type="primary"
            htmlType="submit"
            size="large"
            block
            loading={loading}
          >
            เข้าสู่ระบบ
          </Button>
        </Form.Item>
      </Form>
    </AuthLayout>
  )
}
