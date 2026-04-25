import { Button, Card, Checkbox, Form, Input, Typography } from 'antd'
import { Link } from 'react-router-dom'
import sabaiHorLogo from '../img/SabaiHorLogo.png'

type RegisterValues = {
  fullName: string
  email: string
  password: string
  confirm: string
  acceptTerms: boolean
}

export function RegisterPage() {
  function onFinish(values: RegisterValues) {
    void values
    // เชื่อมต่อ API สมัครสมาชิกเมื่อพร้อม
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
            สมัครสมาชิก
          </Typography.Title>
        </header>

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
              <Button type="link" className="!inline !h-auto !p-0" htmlType="button">
                เงื่อนไขการใช้งาน
              </Button>{' '}
              และ{' '}
              <Button type="link" className="!inline !h-auto !p-0" htmlType="button">
                นโยบายความเป็นส่วนตัว
              </Button>
            </Checkbox>
          </Form.Item>
          <Form.Item className="!mb-0 !mt-2">
            <Button type="primary" htmlType="submit" size="large" block>
              สร้างบัญชี
            </Button>
          </Form.Item>
        </Form>

        <div className="mt-5 text-center text-slate-600">
          มีบัญชีแล้ว?{' '}
          <Link
            to="/login"
            className="font-semibold text-[#1e5a8a] no-underline hover:text-[#0f766e]"
          >
            เข้าสู่ระบบ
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
