import {
  DeleteOutlined,
  EditOutlined,
  HomeOutlined,
  PlusOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Card,
  Empty,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Skeleton,
  Space,
  Typography,
} from 'antd'
import { useEffect, useState } from 'react'
import {
  apartments,
  type Apartment,
  type CreateApartmentInput,
} from '../lib/apartments'

const { Title, Paragraph, Text } = Typography

type FormValues = {
  name: string
  address?: string
  description?: string
  totalRooms?: number
}

export function ApartmentsPage() {
  const { message } = AntApp.useApp()
  const [items, setItems] = useState<Apartment[] | null>(null)
  const [open, setOpen] = useState(false)
  const [editing, setEditing] = useState<Apartment | null>(null)
  const [saving, setSaving] = useState(false)
  const [form] = Form.useForm<FormValues>()

  useEffect(() => {
    let alive = true
    apartments
      .list()
      .then((list) => {
        if (alive) setItems(list)
      })
      .catch(() => {
        if (alive) {
          setItems([])
          void message.error('โหลดรายการหอพักไม่สำเร็จ')
        }
      })
    return () => {
      alive = false
    }
  }, [message])

  function openCreate() {
    setEditing(null)
    form.resetFields()
    setOpen(true)
  }

  function openEdit(a: Apartment) {
    setEditing(a)
    form.setFieldsValue({
      name: a.name,
      address: a.address,
      description: a.description,
      totalRooms: a.totalRooms,
    })
    setOpen(true)
  }

  async function handleSubmit() {
    try {
      const values = await form.validateFields()
      setSaving(true)
      const payload: CreateApartmentInput = {
        name: values.name.trim(),
        address: values.address?.trim() ?? '',
        description: values.description?.trim() ?? '',
        totalRooms: values.totalRooms ?? 0,
      }
      if (editing) {
        const updated = await apartments.update(editing.id, payload)
        setItems((prev) =>
          prev ? prev.map((x) => (x.id === updated.id ? updated : x)) : prev,
        )
        void message.success('อัปเดตหอพักเรียบร้อยแล้ว')
      } else {
        const created = await apartments.create(payload)
        setItems((prev) => (prev ? [created, ...prev] : [created]))
        void message.success('สร้างหอพักเรียบร้อยแล้ว')
      }
      setOpen(false)
      setEditing(null)
    } catch (err) {
      const apiErr = err as { message?: string; errorFields?: unknown }
      if (!apiErr.errorFields && apiErr.message) {
        void message.error(apiErr.message)
      }
    } finally {
      setSaving(false)
    }
  }

  async function handleDelete(a: Apartment) {
    try {
      await apartments.remove(a.id)
      setItems((prev) => (prev ? prev.filter((x) => x.id !== a.id) : prev))
      void message.success('ลบหอพักเรียบร้อยแล้ว')
    } catch (err) {
      const apiErr = err as { message?: string }
      void message.error(apiErr.message ?? 'ลบหอพักไม่สำเร็จ')
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <Title level={3} className="!mb-1">
            หอพักของฉัน
          </Title>
          <Paragraph className="!mb-0 text-slate-600">
            ข้อมูลนี้มองเห็นได้เฉพาะบัญชีของคุณเท่านั้น
          </Paragraph>
        </div>
        <Button
          type="primary"
          icon={<PlusOutlined />}
          onClick={openCreate}
          size="large"
        >
          เพิ่มหอพัก
        </Button>
      </div>

      {items === null ? (
        <Card className="border-sky-900/10">
          <Skeleton active paragraph={{ rows: 3 }} />
        </Card>
      ) : items.length === 0 ? (
        <Card className="border-sky-900/10">
          <Empty description="ยังไม่มีหอพัก">
            <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>
              เพิ่มหอพักแรก
            </Button>
          </Empty>
        </Card>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {items.map((a) => (
            <Card
              key={a.id}
              className="border-sky-900/10 shadow-sm transition-shadow hover:shadow-md"
              title={
                <Space>
                  <HomeOutlined className="text-[#1e5a8a]" />
                  <span>{a.name}</span>
                </Space>
              }
              extra={
                <Text type="secondary" className="!text-xs">
                  {a.totalRooms} ห้อง
                </Text>
              }
              actions={[
                <Button
                  key="edit"
                  type="text"
                  icon={<EditOutlined />}
                  onClick={() => openEdit(a)}
                >
                  แก้ไข
                </Button>,
                <Popconfirm
                  key="delete"
                  title="ลบหอพัก?"
                  description="การลบจะไม่สามารถเรียกคืนได้"
                  okText="ลบ"
                  cancelText="ยกเลิก"
                  okButtonProps={{ danger: true }}
                  onConfirm={() => handleDelete(a)}
                >
                  <Button type="text" danger icon={<DeleteOutlined />}>
                    ลบ
                  </Button>
                </Popconfirm>,
              ]}
            >
              <Paragraph className="!mb-1 text-sm text-slate-600">
                {a.address || 'ยังไม่ได้ระบุที่อยู่'}
              </Paragraph>
              {a.description ? (
                <Paragraph
                  className="!mb-0 text-xs text-slate-500"
                  ellipsis={{ rows: 3 }}
                >
                  {a.description}
                </Paragraph>
              ) : null}
            </Card>
          ))}
        </div>
      )}

      <Modal
        open={open}
        title={editing ? 'แก้ไขหอพัก' : 'เพิ่มหอพัก'}
        onCancel={() => {
          setOpen(false)
          setEditing(null)
        }}
        onOk={handleSubmit}
        okText={editing ? 'บันทึก' : 'สร้าง'}
        cancelText="ยกเลิก"
        confirmLoading={saving}
        destroyOnClose
      >
        <Form
          form={form}
          layout="vertical"
          initialValues={{ totalRooms: 0 }}
          preserve={false}
        >
          <Form.Item
            name="name"
            label="ชื่อหอพัก"
            rules={[{ required: true, message: 'กรุณากรอกชื่อหอพัก' }]}
          >
            <Input placeholder="เช่น สบายหอ ลาดพร้าว" />
          </Form.Item>
          <Form.Item name="address" label="ที่อยู่">
            <Input placeholder="ที่อยู่หอพัก (ไม่บังคับ)" />
          </Form.Item>
          <Form.Item
            name="totalRooms"
            label="จำนวนห้อง"
            rules={[
              {
                type: 'number',
                min: 0,
                message: 'จำนวนห้องต้องไม่ติดลบ',
              },
            ]}
          >
            <InputNumber min={0} className="!w-full" />
          </Form.Item>
          <Form.Item name="description" label="รายละเอียด">
            <Input.TextArea
              rows={3}
              placeholder="หมายเหตุหรือรายละเอียดเพิ่มเติม (ไม่บังคับ)"
            />
          </Form.Item>
        </Form>
      </Modal>
    </div>
  )
}
