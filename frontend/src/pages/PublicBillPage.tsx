import { App as AntApp, Result, Spin } from 'antd'
import { useEffect, useState } from 'react'
import { useParams } from 'react-router-dom'
import { BillPrintView } from '../components/BillPrintView'
import { MoveInBillPrintView } from '../components/MoveInBillPrintView'
import { MoveOutBillPrintView } from '../components/MoveOutBillPrintView'
import { type Bill, type GeneratedBill } from '../lib/billTemplate'
import { type MoveInBill } from '../lib/moveInTemplate'
import { publicBillApi, type PublicBillResponse } from '../lib/lineSettings'

// Public route reached via the signed token in LINE Flex Messages.
// No JWT — auth is the HMAC-signed token in the URL.
export function PublicBillPage() {
  const { token = '' } = useParams<{ token: string }>()
  const { message } = AntApp.useApp()

  const [data, setData] = useState<PublicBillResponse | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    if (!token) return
    let alive = true
    setLoading(true)
    publicBillApi
      .fetch(token)
      .then((res) => {
        if (alive) setData(res)
      })
      .catch((err: any) => {
        if (!alive) return
        setError(err?.message ?? 'ลิงก์ไม่ถูกต้องหรือหมดอายุ')
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [token, message])

  if (loading) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <Spin size="large" />
      </div>
    )
  }

  if (error || !data) {
    return (
      <Result
        status="error"
        title="ไม่สามารถเปิดบิลได้"
        subTitle={error ?? 'ลิงก์ไม่ถูกต้องหรือหมดอายุ'}
      />
    )
  }

  if (data.kind === 'monthly') {
    const bill = billToGeneratedBill(data.bill)
    return <BillPrintView bills={[bill]} />
  }
  if (data.kind === 'moveOut') {
    return <MoveOutBillPrintView bills={[data.bill]} />
  }
  return <MoveInBillPrintView bills={[data.bill as MoveInBill]} />
}

function billToGeneratedBill(bill: Bill): GeneratedBill {
  return {
    title: bill.templateSnapshot.title,
    businessName: bill.templateSnapshot.businessName,
    address: bill.templateSnapshot.address,
    contactLine: bill.templateSnapshot.contactLine,
    logoDataUrl: bill.templateSnapshot.logoDataUrl,
    bankAccountName: bill.templateSnapshot.bankAccountName,
    bankAccountNumber: bill.templateSnapshot.bankAccountNumber,
    bankName: bill.templateSnapshot.bankName,
    dueNotice: bill.templateSnapshot.dueNotice,
    lateFeeNotice: bill.templateSnapshot.lateFeeNotice,
    qrDataUrl: bill.templateSnapshot.qrDataUrl,
    qrCaption: bill.templateSnapshot.qrCaption,
    roomNumber: bill.roomNumber,
    tenantName: bill.tenantName,
    month: bill.month,
    year: bill.year,
    billDate: bill.billDate,
    billNumber: bill.billNumber,
    lines: bill.lines,
    grandTotal: bill.grandTotal,
    dueDate: bill.dueDate,
    // The public API annotates live penalty on pending bills — surface it
    // so the tenant sees today's late fee + net total, matching the flex.
    penaltyAmount: bill.penaltyAmount,
    daysOverdue: bill.daysOverdue,
    penaltyPerDay: bill.penaltyPerDay,
  }
}
