import {
  Button,
  Card,
  Checkbox,
  Flex,
  Form,
  Input,
  Typography,
} from 'antd'
import { Link } from 'react-router-dom'
import sabaiHorLogo from '../img/SabaiHorLogo.png'

type LoginValues = {
  email: string
  password: string
  remember?: boolean
}

export function LoginPage() {
  function onFinish(_values: LoginValues) {
    void _values
    // เชื่อมต่อ API เมื่อพร้อม
  }

  return (
    <div className="flex min-h-screen items-center justify-center bg-gradient-to-br from-sky-50 via-emerald-50/80 to-white px-5 py-8">
      <Card
        className="w-full max-w-md border border-sky-900/10 shadow-[0_12px_40px_rgba(30,90,138,0.12)]"
        styles={{ body: { padding: '2rem 1.75rem' } }}
      >
        <header className="mb-6 text-center">
          <img
            src={sabaiHorLogo}
            alt="สบายหอ SabaiHor"
            className="mx-auto mb-4 block h-auto w-full max-w-[280px] object-contain"
          />
          <Typography.Title
            level={3}
            className="!mb-0 !mt-0 bg-gradient-to-r from-[#1e5a8a] to-[#0f766e] bg-clip-text !font-semibold text-transparent"
          >
            เข้าสู่ระบบ
          </Typography.Title>
        </header>

        <Form<LoginValues>
          layout="vertical"
          requiredMark={false}
          onFinish={onFinish}
          autoComplete="off"
        >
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
            rules={[{ required: true, message: 'กรุณากรอกรหัสผ่าน' }]}
          >
            <Input.Password size="large" placeholder="••••••••" />
          </Form.Item>
          <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
            <Form.Item name="remember" valuePropName="checked" noStyle>
              <Checkbox>จดจำการเข้าสู่ระบบ</Checkbox>
            </Form.Item>
            <Button type="link" className="!p-0" htmlType="button">
              ลืมรหัสผ่าน?
            </Button>
          </Flex>
          <Form.Item className="!mb-0 !mt-4">
            <Button type="primary" htmlType="submit" size="large" block>
              เข้าสู่ระบบ
            </Button>
          </Form.Item>
        </Form>

        <div className="mt-5 text-center text-slate-600">
          ยังไม่มีบัญชี?{' '}
          <Link
            to="/register"
            className="font-semibold text-[#1e5a8a] no-underline hover:text-[#0f766e]"
          >
            สมัครสมาชิก
          </Link>
        </div>

        <div className="mt-4 text-center">
          <Link
            to="/"
            className="text-slate-500 no-underline transition-colors hover:text-[#1e5a8a]"
          >
            ← กลับหน้าหลัก
          </Link>
        </div>
      </Card>
    </div>
  )
}
