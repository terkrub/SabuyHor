import {
  CheckCircleFilled,
  HomeOutlined,
  SafetyCertificateOutlined,
  TeamOutlined,
} from '@ant-design/icons'
import { Typography } from 'antd'
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import sabaiHorLogo from '../img/SabaiHorLogo.png'
import { BrandText } from './BrandText'

type Props = {
  title: string
  subtitle?: string
  children: ReactNode
  footer?: ReactNode
}

const highlights = [
  {
    icon: <HomeOutlined />,
    title: 'จัดการห้องพัก',
    desc: 'ดูสถานะห้อง ว่าง/ไม่ว่าง แบบเรียลไทม์',
  },
  {
    icon: <TeamOutlined />,
    title: 'ติดตามผู้เช่า',
    desc: 'บันทึกสัญญา รายชื่อ และการติดต่อ',
  },
  {
    icon: <SafetyCertificateOutlined />,
    title: 'ปลอดภัย',
    desc: 'ข้อมูลเข้ารหัส เห็นเฉพาะหอของคุณ',
  },
]

export function AuthLayout({ title, subtitle, children, footer }: Props) {
  return (
    <div className="min-h-screen bg-slate-50">
      <div className="flex min-h-screen">
        {/* Left brand panel — full-bleed on desktop, hidden on mobile */}
        <aside className="relative hidden w-[44%] max-w-[640px] overflow-hidden bg-gradient-to-br from-[#0b2d4a] via-[#124c78] to-[#0f766e] text-white lg:block">
          {/* Decorative orbs */}
          <div
            aria-hidden
            className="pointer-events-none absolute -left-24 -top-24 h-72 w-72 rounded-full bg-white/10 blur-3xl"
          />
          <div
            aria-hidden
            className="pointer-events-none absolute -bottom-40 -right-20 h-96 w-96 rounded-full bg-emerald-300/20 blur-3xl"
          />
          <div
            aria-hidden
            className="pointer-events-none absolute inset-0 opacity-[0.06]"
            style={{
              backgroundImage:
                'radial-gradient(circle at 1px 1px, white 1px, transparent 0)',
              backgroundSize: '24px 24px',
            }}
          />

          <div className="relative flex h-full min-h-screen flex-col px-12 py-10 xl:px-16">
            {/* Top: logo lockup */}
            <Link to="/" className="inline-flex items-center gap-3">
              <img
                src={sabaiHorLogo}
                alt="สบายหอ"
                className="h-11 w-11 rounded-xl bg-white p-1.5 shadow-sm"
              />
              <span className="text-xl font-semibold tracking-wide">
                <BrandText size="lg" light />
              </span>
            </Link>

            {/* Middle: hero copy */}
            <div className="my-auto max-w-md py-16">
              <Typography.Title
                level={2}
                className="!mb-4 !font-semibold !leading-snug !text-white"
              >
                ระบบจัดการหอพัก
                <br />
                ที่เจ้าของใช้ง่าย
                <br />
                ครบจบในที่เดียว
              </Typography.Title>
              <Typography.Paragraph className="!mb-10 !text-base !text-white/80">
                ตั้งแต่ข้อมูลห้อง ผู้เช่า สัญญา ไปจนถึงบิลและรายได้
                ทุกอย่างถูกแยกตามบัญชีของคุณ
              </Typography.Paragraph>

              <ul className="space-y-4">
                {highlights.map((h) => (
                  <li key={h.title} className="flex items-start gap-3">
                    <span className="mt-0.5 flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-lg bg-white/10 text-white/90 ring-1 ring-inset ring-white/15">
                      {h.icon}
                    </span>
                    <div>
                      <div className="font-semibold text-white">{h.title}</div>
                      <div className="text-sm text-white/70">{h.desc}</div>
                    </div>
                  </li>
                ))}
              </ul>
            </div>

            {/* Bottom: legal */}
            <div className="flex items-center gap-2 text-xs text-white/55">
              <CheckCircleFilled className="text-emerald-300/80" />
              <span>
                © {new Date().getFullYear()} <BrandText size="sm" light /> · SabaiHor — ข้อมูลปลอดภัย
                เข้ารหัสทุกบัญชี
              </span>
            </div>
          </div>
        </aside>

        {/* Right form panel. overflow-hidden clips the decorative orbs below
            (they use negative offsets) so they don't trigger horizontal page
            scroll — the form content is a centered max-w card, never clipped. */}
        <main className="relative flex flex-1 items-center justify-center overflow-hidden px-4 py-10 sm:px-8 lg:px-12">
          {/* Subtle background orbs on the right side for visual balance */}
          <div
            aria-hidden
            className="pointer-events-none absolute -right-32 top-1/4 h-80 w-80 rounded-full bg-sky-200/40 blur-3xl"
          />
          <div
            aria-hidden
            className="pointer-events-none absolute -left-20 bottom-0 h-72 w-72 rounded-full bg-emerald-200/30 blur-3xl"
          />

          <div className="relative w-full max-w-[420px]">
            {/* Mobile logo */}
            <div className="mb-8 flex flex-col items-center text-center lg:hidden">
              <Link to="/" className="inline-flex items-center gap-3">
                <img
                  src={sabaiHorLogo}
                  alt="สบายหอ"
                  className="h-12 w-12 rounded-xl bg-white p-1.5 shadow-sm ring-1 ring-slate-900/5"
                />
                <span className="text-xl font-semibold text-slate-800">
                  <BrandText size="lg" />
                </span>
              </Link>
            </div>

            <header className="mb-8">
              <Typography.Title
                level={2}
                className="!mb-2 !font-semibold !text-slate-900"
              >
                {title}
              </Typography.Title>
              {subtitle ? (
                <Typography.Paragraph className="!mb-0 text-slate-500">
                  {subtitle}
                </Typography.Paragraph>
              ) : null}
            </header>

            {children}

            {footer ? (
              <div className="mt-8 border-t border-slate-200 pt-6 text-center">
                {footer}
              </div>
            ) : null}

            <p className="mt-10 text-center text-xs text-slate-400 lg:hidden">
              © {new Date().getFullYear()} <BrandText size="sm" /> · SabaiHor
            </p>
          </div>
        </main>
      </div>
    </div>
  )
}
