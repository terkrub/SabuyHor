import { ClearOutlined } from '@ant-design/icons'
import {
  App as AntApp,
  Button,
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
import { useLayoutEffect, useState } from 'react'
import { rooms, type CreateRoomInput, type Room, type UpdateRoomInput } from '../lib/rooms'
import {
  THAI_DATE_PICKER_FORMAT,
  thaiBuddhistPickerLocale,
} from '../lib/thaiDatePicker'

// Sentinel sent to the backend to mean "clear this date field". The backend
// (room_controller.go) interprets a non-nil time.Time with IsZero() == true
// as $unset; nil/null is treated as "no change", which is why we can't just
// send null when the user clears the picker.
const ZERO_TIME = '0001-01-01T00:00:00Z'

function dateOrZero(d: Dayjs | null | undefined): string {
  return d ? d.toISOString() : ZERO_TIME
}

const { Title } = Typography

type FormValues = {
  number: string
  tenantName?: string
  tenantPhone?: string
  emergencyName?: string
  emergencyPhone?: string
  moveInAt?: Dayjs | null
  moveOutAt?: Dayjs | null
  keyCards?: number
  deposit?: number
  backupCode?: string
  roomPrice?: number | null
}

/** The complete field set for one room — EVERY key is written, never a
 *  partial patch. A missing key would leave whatever the previously-edited
 *  room put in the shared form store, which is precisely the bug that let
 *  room A's tenant data get saved onto room B. */
function formValuesFor(mode: 'create' | 'edit', room: Room | null): FormValues {
  if (mode === 'edit' && room) {
    return {
      number: room.number,
      tenantName: room.tenantName ?? '',
      tenantPhone: room.tenantPhone ?? '',
      emergencyName: room.emergencyName ?? '',
      emergencyPhone: room.emergencyPhone ?? '',
      moveInAt: room.moveInAt ? dayjs(room.moveInAt) : null,
      moveOutAt: room.moveOutAt ? dayjs(room.moveOutAt) : null,
      keyCards: room.keyCards,
      deposit: room.deposit,
      backupCode: room.backupCode ?? '',
      roomPrice: room.roomPrice ?? null,
    }
  }
  return {
    number: '',
    tenantName: '',
    tenantPhone: '',
    emergencyName: '',
    emergencyPhone: '',
    moveInAt: null,
    moveOutAt: null,
    keyCards: 0,
    deposit: 0,
    backupCode: '',
    roomPrice: null,
  }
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
  const { message, modal } = AntApp.useApp()
  const [form] = Form.useForm<FormValues>()
  const [submitting, setSubmitting] = useState(false)
  const [clearing, setClearing] = useState(false)

  // THE room-mixing fix. This component stays mounted for the whole page, so
  // one form store is shared by every room the owner edits in a session. That
  // store used to keep the previous room's values across a close (rc-form
  // writes each field back to its captured initialValues as the field
  // unmounts, and the next open lets that stale store win the merge with
  // initialValues) — so room B's form silently held, and saved, room A's data.
  //
  // Rather than trying to clear the store on the way out (antd's teardown
  // order makes that unreliable — resetFields lands while the content is
  // unmounted, and clearOnDestroy can wipe a live form under StrictMode), the
  // modal keeps its content permanently mounted via forceRender below and
  // REWRITES every field on the way IN. formValuesFor covers all keys, so
  // nothing can survive from the room edited before this one.
  //
  // Layout effect, not a plain effect: values must land before the browser
  // paints the opening dialog, so a stale value can never be shown.
  //
  // resetFields THEN setFieldsValue: the reset clears per-field state that
  // values alone don't touch (touched/dirty flags and validation errors —
  // which now outlive a close, since the fields never unmount), and it is safe
  // here precisely because initialValues is a static blank slate. The write
  // that follows fills in the room.
  //
  // Deps are keyed on room.id: re-seed when the TARGET room changes, not when
  // its object identity churns — a background rooms refresh must not wipe what
  // the owner is typing. (The directive has to sit directly above the deps
  // array, which is the line the rule reports on.)
  useLayoutEffect(() => {
    if (!open) return
    form.resetFields()
    form.setFieldsValue(formValuesFor(mode, room))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, mode, room?.id, form])

  // Whether there's any rental info worth clearing. Used to hide the
  // ล้างข้อมูลผู้เช่า button when the room is already vacant. backupCode is
  // intentionally excluded — it's a room property (door/keypad code), not
  // tenant data, so clearing-tenant doesn't touch it.
  const hasRentalInfo = !!(
    room && (
      room.tenantName?.trim() ||
      room.tenantPhone?.trim() ||
      room.emergencyName?.trim() ||
      room.emergencyPhone?.trim() ||
      room.moveInAt ||
      room.moveOutAt ||
      (room.deposit && room.deposit > 0) ||
      (room.keyCards && room.keyCards > 0)
    )
  )

  async function handleSubmit() {
    setSubmitting(true)
    try {
      const v = await form.validateFields()
      const payload: CreateRoomInput & UpdateRoomInput = {
        number: mode === 'edit' && room ? room.number : (v.number?.trim() ?? ''),
        tenantName: v.tenantName?.trim() ?? '',
        tenantPhone: v.tenantPhone?.trim() ?? '',
        emergencyName: v.emergencyName?.trim() ?? '',
        emergencyPhone: v.emergencyPhone?.trim() ?? '',
        moveInAt: dateOrZero(v.moveInAt),
        moveOutAt: dateOrZero(v.moveOutAt),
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
    } finally {
      setSubmitting(false)
    }
  }

  // Wipe all tenant-tied fields back to a vacant state. Preserves backupCode
  // (room hardware) and roomPrice (room property), and never touches the
  // room number itself.
  async function handleClearRentalInfo() {
    if (!room) return
    const confirmed = await new Promise<boolean>((resolve) => {
      modal.confirm({
        title: `ล้างข้อมูลผู้เช่าห้อง ${room.number}?`,
        content:
          'ระบบจะลบชื่อผู้เช่า เบอร์ติดต่อ ผู้ติดต่อฉุกเฉิน วันที่เข้าพัก/ย้ายออก ' +
          'เงินมัดจำ และจำนวนคีย์การ์ด — ใช้เมื่อผู้เช่าย้ายออกแล้ว (รหัสสำรองและค่าเช่าพิเศษจะไม่ถูกลบ)',
        okText: 'ล้างข้อมูล',
        cancelText: 'ยกเลิก',
        okButtonProps: { danger: true },
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      })
    })
    if (!confirmed) return

    setClearing(true)
    try {
      const saved = await rooms.update(room.id, {
        tenantName: '',
        tenantPhone: '',
        emergencyName: '',
        emergencyPhone: '',
        moveInAt: ZERO_TIME,
        moveOutAt: ZERO_TIME,
        keyCards: 0,
        deposit: 0,
        // backupCode + roomPrice intentionally omitted → backend leaves them alone
      })
      void message.success(`ล้างข้อมูลผู้เช่าห้อง ${saved.number} แล้ว`)
      onSaved(saved, 'edit')
      onClose()
    } catch (err) {
      const apiErr = err as { message?: string }
      void message.error(apiErr.message ?? 'ล้างข้อมูลไม่สำเร็จ')
    } finally {
      setClearing(false)
    }
  }

  // Custom footer so we can left-align the danger "clear rental info" action
  // away from the primary save/cancel pair.
  const showClear = mode === 'edit' && hasRentalInfo
  const footer = (
    <div className="flex w-full items-center justify-between">
      <div>
        {showClear && (
          <Button
            type="text"
            danger
            icon={<ClearOutlined />}
            onClick={handleClearRentalInfo}
            loading={clearing}
            disabled={submitting}
          >
            ล้างข้อมูลผู้เช่า
          </Button>
        )}
      </div>
      <div className="flex gap-2">
        <Button onClick={onClose} disabled={submitting || clearing}>
          ยกเลิก
        </Button>
        <Button
          type="primary"
          onClick={handleSubmit}
          loading={submitting}
          disabled={clearing}
        >
          {mode === 'edit' ? 'บันทึก' : 'เพิ่ม'}
        </Button>
      </div>
    </div>
  )

  return (
    <Modal
      open={open}
      onCancel={onClose}
      title={mode === 'edit' ? `แก้ไขห้อง ${room?.number ?? ''}` : 'เพิ่มห้องใหม่'}
      width={640}
      // forceRender + NO destroyOnClose/destroyOnHidden: keep the Form mounted
      // so the setFieldsValue above always has a live store to write into.
      // Destroying the content between opens is what let the previous room's
      // values linger in the store (see the effect). Same reasoning as the
      // apartment edit modal in ApartmentsPage.
      forceRender
      footer={footer}
    >
      <Form<FormValues>
        form={form}
        layout="vertical"
        // Blank-slate defaults only. The room's actual values are written by
        // the setFieldsValue layout effect on every open — keeping a second,
        // room-dependent source of truth here is what made the old merge
        // behaviour (initialValues vs. leftover store) so hard to reason about.
        initialValues={formValuesFor('create', null)}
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
            <Form.Item name="emergencyName" label="ชื่อผู้ติดต่อฉุกเฉิน">
              <Input placeholder="เช่น ญาติหรือผู้ปกครอง" />
            </Form.Item>
          </Col>
          <Col xs={24} sm={12}>
            <Form.Item name="emergencyPhone" label="เบอร์ติดต่อฉุกเฉิน">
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
