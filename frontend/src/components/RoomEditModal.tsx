import {
  App as AntApp,
  Col,
  DatePicker,
  Divider,
  Form,
  Input,
  InputNumber,
  Modal,
  Row,
  Typography,
} from 'antd'
import dayjs, { type Dayjs } from 'dayjs'
import { rooms, type CreateRoomInput, type Room, type UpdateRoomInput } from '../lib/rooms'
import {
  THAI_DATE_PICKER_FORMAT,
  thaiBuddhistPickerLocale,
} from '../lib/thaiDatePicker'

const { Title } = Typography

type FormValues = {
  number: string
  tenantName?: string
  tenantPhone?: string
  moveInAt?: Dayjs | null
  moveOutAt?: Dayjs | null
  keyCards?: number
  deposit?: number
  backupCode?: string
  roomPrice?: number | null
}

type Props = {
  open: boolean
  apartmentId: string
  room: Room | null
  mode: 'create' | 'edit'
  onClose: () => void
  onSaved: (room: Room, mode: 'create' | 'edit') => void
}

export function RoomEditModal({
  open,
  apartmentId,
  room,
  mode,
  onClose,
  onSaved,
}: Props) {
  const { message } = AntApp.useApp()
  const [form] = Form.useForm<FormValues>()



  async function handleSubmit() {
    try {
      const v = await form.validateFields()
      const payload: CreateRoomInput & UpdateRoomInput = {
        number: mode === 'edit' && room ? room.number : (v.number?.trim() ?? ''),
        tenantName: v.tenantName?.trim() ?? '',
        tenantPhone: v.tenantPhone?.trim() ?? '',
        moveInAt: v.moveInAt ? v.moveInAt.toISOString() : null,
        moveOutAt: v.moveOutAt ? v.moveOutAt.toISOString() : null,
        keyCards: v.keyCards ?? 0,
        deposit: v.deposit ?? 0,
        backupCode: v.backupCode?.trim() ?? '',
        roomPrice: v.roomPrice === null ? -1 : v.roomPrice,
      }
      let saved: Room
      if (mode === 'edit' && room) {
        saved = await rooms.update(room.id, payload)
        void message.success(`อัปเดตห้อง ${saved.number} แล้ว`)
      } else {
        saved = await rooms.create(apartmentId, payload)
        void message.success(`เพิ่มห้อง ${saved.number} แล้ว`)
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
      title={mode === 'edit' ? `แก้ไขห้อง ${room?.number ?? ''}` : 'เพิ่มห้องใหม่'}
      okText={mode === 'edit' ? 'บันทึก' : 'เพิ่ม'}
      cancelText="ยกเลิก"
      width={640}
      destroyOnClose
    >
      <Form<FormValues>
        form={form}
        layout="vertical"
        initialValues={
          mode === 'edit' && room
            ? {
                number: room.number,
                tenantName: room.tenantName,
                tenantPhone: room.tenantPhone,
                moveInAt: room.moveInAt ? dayjs(room.moveInAt) : null,
                moveOutAt: room.moveOutAt ? dayjs(room.moveOutAt) : null,
                keyCards: room.keyCards,
                deposit: room.deposit,
                backupCode: room.backupCode,
                roomPrice: room.roomPrice ?? null,
              }
            : { keyCards: 0, deposit: 0 }
        }
        preserve={false}
      >
        {mode === 'create' && (
          <Form.Item
            name="number"
            label="หมายเลขห้อง"
            rules={[{ required: true, message: 'กรุณากรอกหมายเลขห้อง' }]}
          >
            <Input placeholder="เช่น 101, A01" />
          </Form.Item>
        )}

        <Divider titlePlacement="start" plain>
          <Title level={5} className="!mb-0 !text-slate-600">
            ข้อมูลผู้เช่า
          </Title>
        </Divider>

        <Row gutter={12}>
          <Col xs={24} sm={12}>
            <Form.Item name="tenantName" label="ชื่อผู้เช่า">
              <Input placeholder="เว้นว่างหากยังไม่มีผู้เช่า" />
            </Form.Item>
          </Col>
          <Col xs={24} sm={12}>
            <Form.Item name="tenantPhone" label="เบอร์ติดต่อ">
              <Input placeholder="0812345678" />
            </Form.Item>
          </Col>
          <Col xs={24} sm={12}>
            <Form.Item name="moveInAt" label="วันที่เข้าพัก">
              <DatePicker
                className="!w-full"
                format={THAI_DATE_PICKER_FORMAT}
                locale={thaiBuddhistPickerLocale}
              />
            </Form.Item>
          </Col>
          <Col xs={24} sm={12}>
            <Form.Item name="moveOutAt" label="วันที่ย้ายออก">
              <DatePicker
                className="!w-full"
                format={THAI_DATE_PICKER_FORMAT}
                locale={thaiBuddhistPickerLocale}
              />
            </Form.Item>
          </Col>
        </Row>

        <Divider titlePlacement="start" plain>
          <Title level={5} className="!mb-0 !text-slate-600">
            รายละเอียดเพิ่มเติม
          </Title>
        </Divider>

        <Row gutter={12}>
          <Col xs={24} sm={8}>
            <Form.Item
              name="keyCards"
              label="จำนวนคีย์การ์ด"
              rules={[{ type: 'number', min: 0, message: 'ต้องไม่ติดลบ' }]}
            >
              <InputNumber min={0} className="!w-full" />
            </Form.Item>
          </Col>
          <Col xs={24} sm={8}>
            <Form.Item
              name="deposit"
              label="เงินมัดจำ (บาท)"
              rules={[{ type: 'number', min: 0, message: 'ต้องไม่ติดลบ' }]}
            >
              <InputNumber min={0} step={500} className="!w-full" addonAfter="บาท" />
            </Form.Item>
          </Col>
          <Col xs={24} sm={8}>
            <Form.Item name="backupCode" label="รหัสสำรอง">
              <Input placeholder="เช่น 4521" maxLength={32} />
            </Form.Item>
          </Col>
          <Col xs={24} sm={8}>
            <Form.Item name="roomPrice" label="ค่าเช่าห้อง (พิเศษ)">
              <InputNumber min={0} step={100} className="!w-full" addonAfter="บาท" placeholder="ตามราคาหอพัก" />
            </Form.Item>
          </Col>
        </Row>
      </Form>
    </Modal>
  )
}
