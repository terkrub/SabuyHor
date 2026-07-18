import {
  ApartmentOutlined,
  AuditOutlined,
  DashboardOutlined,
  FileAddOutlined,
  FileProtectOutlined,
  FileSearchOutlined,
  FormOutlined,
  HistoryOutlined,
  InboxOutlined,
  LoginOutlined,
  MessageOutlined,
  PrinterOutlined,
  SafetyCertificateOutlined,
  ScanOutlined,
  ShopOutlined,
  TeamOutlined,
  WalletOutlined,
} from '@ant-design/icons'
import type { ReactNode } from 'react'
import type { Apartment } from './apartments'

/** Sidebar grouping. Order here is the order rendered in the rail. */
export type NavGroup = 'main' | 'ops' | 'docs' | 'line'

export const NAV_GROUPS: { key: NavGroup; label: string }[] = [
  { key: 'main', label: '' },
  { key: 'ops', label: 'ดำเนินงาน' },
  { key: 'docs', label: 'เอกสาร' },
  { key: 'line', label: 'LINE และผู้เช่า' },
]

export type ApartmentNavItem = {
  key: string
  /** Path segment under /apartments/:id ('' = the Overview index). */
  to: string
  label: string
  icon: ReactNode
  group: NavGroup
  /** Optional visibility gate by role. Undefined = visible to anyone with
   *  access to the apartment. Uses apartmentRole helpers from apartments.ts. */
  gate?: (a: Apartment | null | undefined) => boolean
}

/** The full apartment-workspace menu — every section is a first-class,
 *  always-visible item (no more hidden "เพิ่มเติม" dropdown). */
export const APARTMENT_NAV: ApartmentNavItem[] = [
  { key: 'overview', to: '', label: 'ภาพรวม', icon: <DashboardOutlined />, group: 'main' },

  { key: 'rooms', to: 'rooms', label: 'ห้องพัก', icon: <ApartmentOutlined />, group: 'ops' },
  { key: 'finance', to: 'finance', label: 'การเงิน', icon: <WalletOutlined />, group: 'ops' },
  { key: 'bills', to: 'bills', label: 'ประวัติบิล', icon: <HistoryOutlined />, group: 'ops' },

  { key: 'create-bill', to: 'create-bill', label: 'สร้างบิล', icon: <FileAddOutlined />, group: 'docs' },
  { key: 'lease-contracts', to: 'lease-contracts', label: 'สัญญาเช่า', icon: <FileProtectOutlined />, group: 'docs' },
  { key: 'profile', to: 'profile', label: 'ตั้งค่าหอพัก / การชำระเงิน', icon: <ShopOutlined />, group: 'docs' },
  { key: 'lease-template', to: 'lease-template', label: 'ตั้งค่าสัญญาเช่า', icon: <AuditOutlined />, group: 'docs' },
  { key: 'bill-template', to: 'bill-template', label: 'ตั้งค่าบิลรายเดือน', icon: <PrinterOutlined />, group: 'docs' },
  { key: 'reservation-template', to: 'reservation-template', label: 'ตั้งค่าใบจอง', icon: <FormOutlined />, group: 'docs' },
  { key: 'move-in-template', to: 'move-in-template', label: 'ตั้งค่าบิลแรกเข้า', icon: <LoginOutlined />, group: 'docs' },

  { key: 'line-settings', to: 'line-settings', label: 'ตั้งค่า LINE', icon: <MessageOutlined />, group: 'line' },
  { key: 'line-users', to: 'line-users', label: 'ผู้ใช้ LINE', icon: <TeamOutlined />, group: 'line' },
  { key: 'slip-review', to: 'slip-review', label: 'ตรวจสอบสลิป', icon: <FileSearchOutlined />, group: 'line' },
  { key: 'slip-test', to: 'slip-test', label: 'ทดสอบสลิป', icon: <ScanOutlined />, group: 'line' },
  { key: 'move-out-requests', to: 'move-out-requests', label: 'คำขอผู้เช่า', icon: <InboxOutlined />, group: 'line' },
  { key: 'members', to: 'members', label: 'สมาชิก', icon: <SafetyCertificateOutlined />, group: 'line' },
]

/** Human-readable Thai title for a section, used by the top bar / breadcrumb.
 *  Falls back to the apartment name for the Overview index. */
export function navTitle(pathname: string, apartmentId: string): string {
  const base = `/apartments/${apartmentId}`
  const rest = pathname.startsWith(base) ? pathname.slice(base.length).replace(/^\//, '') : ''
  const seg = rest.split('/')[0] ?? ''
  const match = APARTMENT_NAV.find((i) => i.to === seg)
  return match?.label ?? 'ภาพรวม'
}
