import { Button, Card, Space, Typography } from 'antd'
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import sabaiHorLogo from '../img/SabaiHorLogo.png'

const { Title, Paragraph, Text } = Typography

export function HomePage() {
  const [count, setCount] = useState(0)
  const [apiMsg, setApiMsg] = useState<string>('กำลังตรวจสอบเซิร์ฟเวอร์…')

  useEffect(() => {
    fetch('/api/hello')
      .then((r) => r.json())
      .then((data: { message?: string }) =>
        setApiMsg(data.message ?? 'ได้รับข้อมูลไม่ตรงรูปแบบ'),
      )
      .catch(() =>
        setApiMsg(
          'เชื่อมต่อแบ็กเอนด์ไม่ได้ — รัน `go run .` ในโฟลเดอร์ backend (พอร์ต 8080)',
        ),
      )
  }, [])

  return (
    <div className="min-h-screen bg-gradient-to-b from-sky-50/90 via-white to-emerald-50/40">
      <header className="flex flex-wrap items-center justify-end gap-2 border-b border-sky-900/5 bg-white/70 px-4 py-3 backdrop-blur-sm">
        <Link to="/register">
          <Button>สมัครสมาชิก</Button>
        </Link>
        <Link to="/login">
          <Button type="primary">เข้าสู่ระบบ</Button>
        </Link>
      </header>

      <main className="mx-auto max-w-3xl px-5 py-12 text-center">
        <Space direction="vertical" size="large" className="w-full">
          <img
            src={sabaiHorLogo}
            alt="สบายหอ SabaiHor"
            className="mx-auto block h-auto w-full max-w-md object-contain"
          />

          <div>
            <Title level={2} className="!mb-2">
              ยินดีต้อนรับสู่สบายหอ
            </Title>
            <Paragraph className="!mb-0 text-lg text-slate-600">
              ระบบช่วยจัดการหอพักและอพาร์ตเมนต์ให้เจ้าของและผู้ดูแลทำงานง่ายขึ้น
              — ติดตามห้อง ผู้เช่า และรายได้ในที่เดียว
            </Paragraph>
          </div>

          <Card className="border-sky-900/10 text-left shadow-sm">
            <Paragraph className="!mb-2 !font-medium text-slate-800">
              ทดสอบ HMR
            </Paragraph>
            <Paragraph className="!mb-4 text-slate-600">
              แก้ไข <Text code>src/pages/HomePage.tsx</Text> แล้วบันทึก
              เพื่อดูการอัปเดตทันที
            </Paragraph>
            <Space wrap>
              <Button onClick={() => setCount((c) => c + 1)}>
                นับคลิก: {count}
              </Button>
            </Space>
            <Paragraph className="!mb-0 !mt-4">
              <Text type="secondary">สถานะ API: </Text>
              <Text code>{apiMsg}</Text>
            </Paragraph>
          </Card>
        </Space>
      </main>
    </div>
  )
}
