import {
  SaveOutlined,
  WalletOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  AutoComplete,
  DatePicker,
  Form,
  Input,
  InputNumber,
  Modal,
  Radio,
  Button,
  Space,
  Row,
  Col,
  Typography,
  Tag,
} from 'antd'
import dayjs, { type Dayjs } from 'dayjs'

const { Text } = Typography
import { useLayoutEffect } from 'react'
import {
  finance,
  EXPENSE_CATEGORIES,
  INCOME_CATEGORIES,
  type CreateFinanceEntryInput,
  type FinanceEntry,
  type FinanceEntryStatus,
  type FinanceEntryType,
  type UpdateFinanceEntryInput,
} from '../lib/finance'
import {
  THAI_DATE_PICKER_FORMAT,
  thaiBuddhistPickerLocale,
} from '../lib/thaiDatePicker'

type FormValues = {
  type: FinanceEntryType
  status: FinanceEntryStatus
  category?: string
  description?: string
  amount: number
  occurredAt: Dayjs
}

type Props = {
  open: boolean
  apartmentId: string
  entry: FinanceEntry | null
  mode: 'create' | 'edit'
  defaultDate?: Dayjs // used when creating from a specific month context
  onClose: () => void
  onSaved: (entry: FinanceEntry, mode: 'create' | 'edit') => void
}

export function FinanceEntryModal({
  open,
  apartmentId,
  entry,
  mode,
  defaultDate,
  onClose,
  onSaved,
}: Props) {
  const { message } = AntApp.useApp()
  const [form] = Form.useForm<FormValues>()
  const watchType = Form.useWatch('type', form) ?? 'income'
  /* Entries auto-created from a bill are owned by that bill's payment flow —
     their paid/pending status must change there, not here. */
  const billLinked = Boolean(entry?.billId)
  const isBill = mode === 'edit' && entry?.category === 'bill'

  // Layout effect so the values land before the opening dialog is painted —
  // a stale frame here would show the previously-edited entry. resetFields
  // first: the fields never unmount now, so touched flags and validation
  // errors would otherwise survive from the last entry edited.
  useLayoutEffect(() => {
    if (!open) return
    form.resetFields()
    if (mode === 'edit' && entry) {
      form.setFieldsValue({
        type: entry.type,
        status: entry.status,
        category: entry.category,
        description: entry.description,
        amount: entry.amount,
        occurredAt: dayjs(entry.occurredAt),
      })
    } else {
      form.setFieldsValue({
        type: 'income',
        status: 'paid',
        category: '',
        description: '',
        amount: 0,
        occurredAt: defaultDate ?? dayjs(),
      })
    }
  }, [open, mode, entry, defaultDate, form])

  const options = (watchType === 'expense' ? EXPENSE_CATEGORIES : INCOME_CATEGORIES).map(
    (c) => ({ value: c }),
  )

  async function handleSubmit() {
    try {
      const v = await form.validateFields()
      const occurred = v.occurredAt.toDate()
      const payload: CreateFinanceEntryInput & UpdateFinanceEntryInput = {
        type: v.type,
        status: v.status,
        category: v.category?.trim() ?? '',
        description: v.description?.trim() ?? '',
        amount: v.amount,
        // Year/Month default to the occurredAt date — simpler UX than
        // asking users to pick both a date AND a reporting period.
        year: v.occurredAt.year(),
        month: v.occurredAt.month() + 1,
        occurredAt: occurred.toISOString(),
      }
      let saved: FinanceEntry
      if (mode === 'edit' && entry) {
        saved = await finance.update(entry.id, payload)
        void message.success('อัปเดตรายการเรียบร้อยแล้ว')
      } else {
        saved = await finance.create(apartmentId, payload)
        void message.success('บันทึกรายการเรียบร้อยแล้ว')
      }
      onSaved(saved, mode)
      onClose()
    } catch (err) {
      const apiErr = err as { message?: string; errorFields?: unknown }
      if (!apiErr.errorFields && apiErr.message) {
        void message.error(apiErr.message)
      }
    }
  }

  return (
    <Modal
      open={open}
      onCancel={onClose}
      title={
        <Space>
          <WalletOutlined className="text-[#1e5a8a]" />
          <span>{mode === 'edit' ? 'แก้ไขรายการ' : 'เพิ่มรายการ'}</span>
        </Space>
      }
      width={560}
      // forceRender, never destroyOnClose: this modal is mounted once per page
      // and shares one form store across every entry the owner edits. Letting
      // the content unmount between opens leaves the PREVIOUS entry's values in
      // that store (rc-form restores each field on unmount) and the setFields
      // effect below then runs against a dead form — the same defect that had
      // room edits saving one room's data onto another.
      forceRender
      footer={[
        <Button key="cancel" onClick={onClose}>
          ยกเลิก
        </Button>,
        <Button
          key="submit"
          type="primary"
          icon={<SaveOutlined />}
          onClick={handleSubmit}
          size="large"
        >
          {mode === 'edit' ? 'บันทึก' : 'เพิ่ม'}
        </Button>,
      ]}
    >
      <Form<FormValues>
        form={form}
        layout="vertical"
        // Blank-slate defaults only — the effect above is the single source of
        // truth for what each open shows.
        initialValues={{
          type: 'income',
          status: 'paid',
          category: '',
          description: '',
          amount: 0,
          occurredAt: defaultDate ?? dayjs(),
        }}
        preserve={false}
      >
        <div className="space-y-5 pt-3">
          {/* Type & Status */}
          <div className="rounded-xl border border-slate-200 bg-gradient-to-r from-sky-50 to-white p-4">
            <Text strong className="mb-3 block text-sm">
              📋 ประเภท & สถานะ
            </Text>
            <Row gutter={[12, 12]}>
              <Col xs={24} sm={12}>
                <Form.Item name="type" label={<Text type="secondary" className="text-xs">ประเภท</Text>} rules={[{ required: true }]} className="!mb-0">
                  <Radio.Group buttonStyle="solid" className="flex w-full" disabled={isBill}>
                    <Radio.Button value="income" className="flex-1 text-center">รายรับ</Radio.Button>
                    <Radio.Button value="expense" className="flex-1 text-center">รายจ่าย</Radio.Button>
                  </Radio.Group>
                </Form.Item>
              </Col>
              <Col xs={24} sm={12}>
                <Form.Item
                  name="status"
                  label={
                    <Text type="secondary" className="text-xs">
                      สถานะ
                      {billLinked && ' (แก้ที่หน้าบิล)'}
                    </Text>
                  }
                  rules={[{ required: true }]}
                  className="!mb-0"
                  /* A bill-linked entry's status is owned by the bill's payment
                     flow. Editing it here used to silently disagree with the
                     bill; the backend now rejects it, so don't offer the
                     control in the first place. */
                  extra={
                    billLinked ? (
                      <Text type="secondary" className="text-xs">
                        รายการนี้ผูกกับบิล — เปลี่ยนสถานะชำระได้ที่หน้าบิล
                      </Text>
                    ) : undefined
                  }
                >
                  <Radio.Group buttonStyle="outline" className="flex w-full" disabled={billLinked}>
                    <Radio.Button value="paid" className="flex-1 text-center">
                      {watchType === 'income' ? 'ชำระแล้ว' : 'จ่ายแล้ว'}
                    </Radio.Button>
                    <Radio.Button value="pending" className="flex-1 text-center">
                      {watchType === 'income' ? 'ค้างชำระ' : 'ยังไม่จ่าย'}
                    </Radio.Button>
                  </Radio.Group>
                </Form.Item>
              </Col>
            </Row>
          </div>

          {/* Details */}
          <div className="rounded-xl border border-slate-200 p-4">
            <div className="mb-3 flex items-center justify-between">
              <Text strong className="text-sm">
                ⚡ รายละเอียดรายการ
              </Text>
              {isBill && (
                <Tag color="geekblue" className="!m-0 border-0">
                  📄 เชื่อมโยงกับบิล
                </Tag>
              )}
            </div>
            <Row gutter={[12, 12]}>
              <Col xs={24} sm={12}>
                <Form.Item name="category" label={<Text type="secondary" className="text-xs">หมวด</Text>} className="!mb-0">
                  <AutoComplete
                    options={options}
                    placeholder="เลือกหรือพิมพ์หมวดหมู่"
                    filterOption={(input, option) =>
                      (option?.value ?? '').toLowerCase().includes(input.toLowerCase())
                    }
                    allowClear
                    size="large"
                    disabled={isBill}
                  />
                </Form.Item>
              </Col>
              <Col xs={24} sm={12}>
                <Form.Item
                  name="amount"
                  label={<Text type="secondary" className="text-xs">จำนวนเงิน (บาท)</Text>}
                  rules={[
                    { required: true, message: 'กรุณากรอกจำนวนเงิน' },
                    { type: 'number', min: 0, message: 'ต้องไม่ติดลบ' },
                  ]}
                  className="!mb-0"
                >
                  <InputNumber
                    min={0}
                    step={100}
                    className="!w-full"
                    addonAfter="บาท"
                    placeholder="เช่น 4500"
                    size="large"
                    disabled={isBill}
                  />
                </Form.Item>
              </Col>
              <Col xs={24}>
                <Form.Item
                  name="occurredAt"
                  label={<Text type="secondary" className="text-xs">วันที่</Text>}
                  rules={[{ required: true, message: 'กรุณาเลือกวันที่' }]}
                  extra={<Text type="secondary" className="text-[10px]">ใช้เดือน/ปีของวันที่นี้เป็นรอบบัญชี (ปี พ.ศ. ในปฏิทิน)</Text>}
                  className="!mb-0 mt-2"
                >
                  <DatePicker
                    className="!w-full"
                    format={THAI_DATE_PICKER_FORMAT}
                    locale={thaiBuddhistPickerLocale}
                    size="large"
                    disabled={isBill}
                  />
                </Form.Item>
              </Col>
              <Col xs={24}>
                <Form.Item name="description" label={<Text type="secondary" className="text-xs">รายละเอียด</Text>} className="!mb-0 mt-2">
                  <Input.TextArea rows={2} placeholder="บันทึกเพิ่มเติม (ไม่บังคับ)" size="large" />
                </Form.Item>
              </Col>
            </Row>
          </div>
        </div>
      </Form>
    </Modal>
  )
}
