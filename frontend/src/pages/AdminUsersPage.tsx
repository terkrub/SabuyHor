import { SearchOutlined } from '@ant-design/icons'
import { formatThaiPhone } from '../lib/phone'
import {
  App,
  Button,
  Drawer,
  Input,
  InputNumber,
  Table,
  Tag,
  Tooltip,
} from 'antd'
import { useCallback, useEffect, useState } from 'react'
import {
  adminApi,
  type AdminTx,
  type AdminUser,
  type AdminUserDetail,
} from '../lib/admin'

const nf = new Intl.NumberFormat('th-TH')

const TX_LABEL: Record<AdminTx['type'], { th: string; color: string }> = {
  topup: { th: 'เติมเงิน', color: 'green' },
  bonus: { th: 'โบนัส', color: 'cyan' },
  charge: { th: 'ใช้บริการ', color: 'orange' },
  refund: { th: 'คืนเครดิต', color: 'blue' },
  expire: { th: 'หมดอายุ', color: 'red' },
}

export function AdminUsersPage() {
  const { message, modal } = App.useApp()
  const [q, setQ] = useState('')
  const [rows, setRows] = useState<AdminUser[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [loading, setLoading] = useState(true)
  const limit = 25

  const [detail, setDetail] = useState<AdminUserDetail | null>(null)
  const [detailOpen, setDetailOpen] = useState(false)
  const [adjust, setAdjust] = useState<number | null>(null)
  const [reason, setReason] = useState('')
  const [saving, setSaving] = useState(false)

  const load = useCallback(
    (search: string, p: number) => {
      setLoading(true)
      adminApi
        .users(search, p, limit)
        .then((d) => {
          setRows(d.users)
          setTotal(d.total)
        })
        .catch((e) => message.error(e.message ?? 'โหลดผู้ใช้ไม่สำเร็จ'))
        .finally(() => setLoading(false))
    },
    [message],
  )

  useEffect(() => {
    load('', 1)
  }, [load])

  function search() {
    setPage(1)
    load(q, 1)
  }

  function openUser(id: string) {
    setDetail(null)
    setDetailOpen(true)
    setAdjust(null)
    setReason('')
    adminApi
      .user(id)
      .then(setDetail)
      .catch((e) => message.error(e.message ?? 'โหลดข้อมูลไม่สำเร็จ'))
  }

  function submitAdjust() {
    if (!detail || !adjust) return
    modal.confirm({
      title: adjust > 0 ? 'เพิ่มเครดิต' : 'หักเครดิต',
      content: `${adjust > 0 ? 'เพิ่ม' : 'หัก'} ${nf.format(Math.abs(adjust))} เครดิต ให้ ${detail.user.fullName}?`,
      okText: 'ยืนยัน',
      cancelText: 'ยกเลิก',
      onOk: async () => {
        setSaving(true)
        try {
          const res = await adminApi.adjustCredits(detail.user.id, adjust, reason)
          message.success(`ปรับเครดิตแล้ว · คงเหลือ ${nf.format(res.credits)}`)
          setDetailOpen(false)
          load(q, page)
        } catch (e) {
          message.error((e as { message?: string }).message ?? 'ปรับเครดิตไม่สำเร็จ')
        } finally {
          setSaving(false)
        }
      },
    })
  }

  return (
    <div className="space-y-4">
      <h1 className="text-xl font-semibold text-slate-800">ผู้ใช้งาน</h1>

      <div className="flex gap-2">
        <Input
          allowClear
          prefix={<SearchOutlined className="text-slate-400" />}
          placeholder="ค้นหาชื่อหรือเบอร์โทรศัพท์"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onPressEnter={search}
          className="max-w-sm"
        />
        <Button type="primary" onClick={search}>
          ค้นหา
        </Button>
      </div>

      <Table
        rowKey="id"
        size="small"
        loading={loading}
        dataSource={rows}
        onRow={(r) => ({ onClick: () => openUser(r.id), className: 'cursor-pointer' })}
        pagination={{
          current: page,
          pageSize: limit,
          total,
          showSizeChanger: false,
          onChange: (p) => {
            setPage(p)
            load(q, p)
          },
        }}
        columns={[
          {
            title: 'ชื่อ',
            dataIndex: 'fullName',
            render: (v: string, r) => (
              <div>
                <span>{v}</span>
                {r.isAdmin && (
                  <Tag color="geekblue" className="ml-2">
                    แอดมิน
                  </Tag>
                )}
                <div className="text-[11px] text-slate-400">{formatThaiPhone(r.phone)}</div>
              </div>
            ),
          },
          {
            title: 'เครดิตคงเหลือ',
            dataIndex: 'credits',
            align: 'right',
            sorter: (a, b) => a.credits - b.credits,
            render: (v: number) => <span className="tnum">{nf.format(v)}</span>,
          },
          {
            title: 'สมัครเมื่อ',
            dataIndex: 'createdAt',
            align: 'right',
            render: (v: string) =>
              new Date(v).toLocaleDateString('th-TH', {
                day: 'numeric',
                month: 'short',
                year: 'numeric',
              }),
          },
        ]}
      />

      <Drawer
        title={detail?.user.fullName ?? 'กำลังโหลด…'}
        width={460}
        open={detailOpen}
        onClose={() => setDetailOpen(false)}
      >
        {detail && (
          <div className="space-y-5">
            <div>
              <div className="text-sm text-slate-500">{formatThaiPhone(detail.user.phone)}</div>
              <div className="mt-2 flex items-baseline gap-2">
                <span className="text-2xl font-semibold text-slate-800">
                  {nf.format(detail.user.credits)}
                </span>
                <span className="text-sm text-slate-400">เครดิตคงเหลือ</span>
              </div>
              <div className="mt-1 text-xs text-slate-500">
                เติมเงิน {nf.format(detail.user.paidCredits ?? 0)} เครดิต
                {(detail.user.freeCredits ?? 0) > 0 && (
                  <>
                    {' · '}ฟรี {nf.format(detail.user.freeCredits ?? 0)} เครดิต
                    {detail.user.freeCreditsExpireAt &&
                      ` (หมดอายุ ${new Date(
                        detail.user.freeCreditsExpireAt,
                      ).toLocaleDateString('th-TH', {
                        day: 'numeric',
                        month: 'short',
                        year: 'numeric',
                      })})`}
                  </>
                )}
              </div>
            </div>

            <div className="rounded-xl border border-slate-200 p-3">
              <div className="mb-2 text-sm font-medium text-slate-700">
                ปรับเครดิต (ใส่ค่าลบเพื่อหัก)
              </div>
              <div className="flex gap-2">
                <InputNumber
                  className="w-32"
                  value={adjust}
                  onChange={(v) => setAdjust(v)}
                  placeholder="+/- เครดิต"
                />
                <Input
                  placeholder="เหตุผล (ไม่บังคับ)"
                  value={reason}
                  onChange={(e) => setReason(e.target.value)}
                />
                <Button
                  type="primary"
                  loading={saving}
                  disabled={!adjust}
                  onClick={submitAdjust}
                >
                  บันทึก
                </Button>
              </div>
            </div>

            <div>
              <div className="mb-2 text-sm font-medium text-slate-700">
                ประวัติเครดิตล่าสุด
              </div>
              <Table
                rowKey="id"
                size="small"
                dataSource={detail.transactions}
                pagination={{ pageSize: 8, size: 'small' }}
                locale={{ emptyText: 'ยังไม่มีรายการ' }}
                columns={[
                  {
                    title: 'วันที่',
                    dataIndex: 'createdAt',
                    render: (v: string) =>
                      new Date(v).toLocaleDateString('th-TH', {
                        day: 'numeric',
                        month: 'short',
                      }),
                  },
                  {
                    title: 'ประเภท',
                    dataIndex: 'type',
                    render: (t: AdminTx['type']) => (
                      <Tooltip title={TX_LABEL[t]?.th}>
                        <Tag color={TX_LABEL[t]?.color}>{TX_LABEL[t]?.th ?? t}</Tag>
                      </Tooltip>
                    ),
                  },
                  {
                    title: 'จำนวน',
                    dataIndex: 'amount',
                    align: 'right',
                    render: (v: number) => (
                      <span className={v < 0 ? 'text-rose-600' : 'text-emerald-600'}>
                        {v > 0 ? '+' : ''}
                        {nf.format(v)}
                      </span>
                    ),
                  },
                ]}
              />
            </div>
          </div>
        )}
      </Drawer>
    </div>
  )
}
