import {
  App as AntApp,
  AutoComplete,
  DatePicker,
  Form,
  Input,
  InputNumber,
  Modal,
  Radio,
} from 'antd'
import dayjs, { type Dayjs } from 'dayjs'
import { useEffect } from 'react'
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

  useEffect(() => {
    if (!open) return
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
      onOk={handleSubmit}
      title={mode === 'edit' ? 'แก้ไขรายการ' : 'เพิ่มรายการ'}
      okText={mode === 'edit' ? 'บันทึก' : 'เพิ่ม'}
      cancelText="ยกเลิก"
      width={520}
      destroyOnClose
    >
      <Form<FormValues>
        form={form}
        layout="vertical"
        initialValues={{ type: 'income', status: 'paid', amount: 0 }}
        preserve={false}
      >
        <Form.Item name="type" label="ประเภท" rules={[{ required: true }]}>
          <Radio.Group buttonStyle="solid">
            <Radio.Button value="income">รายรับ</Radio.Button>
            <Radio.Button value="expense">รายจ่าย</Radio.Button>
          </Radio.Group>
        </Form.Item>

        <Form.Item name="status" label="สถานะ" rules={[{ required: true }]}>
          <Radio.Group>
            <Radio value="paid">
              {watchType === 'income' ? 'ชำระแล้ว' : 'จ่ายแล้ว'}
            </Radio>
            <Radio value="pending">
              {watchType === 'income' ? 'ค้างชำระ' : 'ยังไม่จ่าย'}
            </Radio>
          </Radio.Group>
        </Form.Item>

        <Form.Item name="category" label="หมวด">
          <AutoComplete
            options={options}
            placeholder="เลือกหรือพิมพ์หมวดหมู่"
            filterOption={(input, option) =>
              (option?.value ?? '').toLowerCase().includes(input.toLowerCase())
            }
            allowClear
          />
        </Form.Item>

        <Form.Item
          name="amount"
          label="จำนวนเงิน (บาท)"
          rules={[
            { required: true, message: 'กรุณากรอกจำนวนเงิน' },
            { type: 'number', min: 0, message: 'ต้องไม่ติดลบ' },
          ]}
        >
          <InputNumber
            min={0}
            step={100}
            className="!w-full"
            addonAfter="บาท"
            placeholder="เช่น 4500"
          />
        </Form.Item>

        <Form.Item
          name="occurredAt"
          label="วันที่"
          rules={[{ required: true, message: 'กรุณาเลือกวันที่' }]}
          extra="ใช้เดือน/ปีของวันที่นี้เป็นรอบบัญชี (ปี พ.ศ. ในปฏิทิน)"
        >
          <DatePicker
            className="!w-full"
            format={THAI_DATE_PICKER_FORMAT}
            locale={thaiBuddhistPickerLocale}
          />
        </Form.Item>

        <Form.Item name="description" label="รายละเอียด">
          <Input.TextArea rows={2} placeholder="บันทึกเพิ่มเติม (ไม่บังคับ)" />
        </Form.Item>
      </Form>
    </Modal>
  )
}
