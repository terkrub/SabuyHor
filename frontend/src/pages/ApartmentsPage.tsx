import {
  ApartmentOutlined,
  DeleteOutlined,
  DollarCircleOutlined,
  EditOutlined,
  FileTextOutlined,
  HomeOutlined,
  MoreOutlined,
  PlusOutlined,
  ThunderboltOutlined,
  ExperimentOutlined,
} from "@ant-design/icons";
import {
  App as AntApp,
  Button,
  Card,
  Col,
  Dropdown,
  Empty,
  Form,
  Input,
  InputNumber,
  Modal,
  Progress,
  Row,
  Skeleton,
  Space,
  Tag,
  Typography,
} from "antd";
import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import {
  apartments,
  type Apartment,
  type CreateApartmentInput,
} from "../lib/apartments";

const { Title, Paragraph } = Typography;

type FormValues = {
  name: string;
  address?: string;
  description?: string;
  monthlyRate?: number;
  waterRate?: number;
  electricRate?: number;
};

// totalRooms / availableRooms are NOT here — they're derived server-side
// from the rooms collection via syncApartmentCounts. Sending stale values
// would (and did) trip the backend's "available <= total" invariant when
// rooms exist.

const thb = new Intl.NumberFormat("th-TH", {
  style: "currency",
  currency: "THB",
  maximumFractionDigits: 0,
});

// Compact format for per-unit utility rates (allows 2 decimals).
const thbUnit = new Intl.NumberFormat("th-TH", {
  style: "currency",
  currency: "THB",
  maximumFractionDigits: 2,
});

export function ApartmentsPage() {
  const { message } = AntApp.useApp();
  const [items, setItems] = useState<Apartment[] | null>(null);
  const [open, setOpen] = useState(false);
  const [editing, setEditing] = useState<Apartment | null>(null);
  const [saving, setSaving] = useState(false);
  const [form] = Form.useForm<FormValues>();

  useEffect(() => {
    let alive = true;
    apartments
      .list()
      .then((list) => {
        if (alive) setItems(list);
      })
      .catch(() => {
        if (alive) {
          setItems([]);
          void message.error("โหลดรายการหอพักไม่สำเร็จ");
        }
      });
    return () => {
      alive = false;
    };
  }, [message]);

  function openCreate() {
    setEditing(null);
    form.resetFields();
    setOpen(true);
  }

  function openEdit(a: Apartment) {
    setEditing(a);
    form.setFieldsValue({
      name: a.name,
      address: a.address,
      description: a.description,
      monthlyRate: a.monthlyRate,
      waterRate: a.waterRate,
      electricRate: a.electricRate,
    });
    setOpen(true);
  }

  async function handleSubmit() {
    try {
      const values = await form.validateFields();
      setSaving(true);
      // totalRooms + availableRooms are deliberately omitted from the
      // payload — both are derived server-side from the rooms collection
      // (room_controller.syncApartmentCounts). Sending stale values from
      // the form would trip the "available <= total" invariant.
      const payload: CreateApartmentInput = {
        name: values.name.trim(),
        address: values.address?.trim() ?? "",
        description: values.description?.trim() ?? "",
        monthlyRate: values.monthlyRate ?? 0,
        waterRate: values.waterRate ?? 0,
        electricRate: values.electricRate ?? 0,
      };
      if (editing) {
        const updated = await apartments.update(editing.id, payload);
        setItems((prev) =>
          prev ? prev.map((x) => (x.id === updated.id ? updated : x)) : prev,
        );
        void message.success("อัปเดตหอพักเรียบร้อยแล้ว");
      } else {
        const created = await apartments.create(payload);
        setItems((prev) => (prev ? [created, ...prev] : [created]));
        void message.success("สร้างหอพักเรียบร้อยแล้ว");
      }
      setOpen(false);
      setEditing(null);
    } catch (err) {
      const apiErr = err as { message?: string; errorFields?: unknown };
      if (!apiErr.errorFields && apiErr.message) {
        void message.error(apiErr.message);
      }
    } finally {
      setSaving(false);
    }
  }

  async function handleDelete(a: Apartment) {
    try {
      await apartments.remove(a.id);
      setItems((prev) => (prev ? prev.filter((x) => x.id !== a.id) : prev));
      void message.success("ลบหอพักเรียบร้อยแล้ว");
    } catch (err) {
      const apiErr = err as { message?: string };
      void message.error(apiErr.message ?? "ลบหอพักไม่สำเร็จ");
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
          {items.map((a) => {
            const occupied = Math.max(0, a.totalRooms - a.availableRooms);
            const occupancy =
              a.totalRooms > 0
                ? Math.round((occupied / a.totalRooms) * 100)
                : 0;
            const expected = occupied * a.monthlyRate;
            const potential = a.totalRooms * a.monthlyRate;
            return (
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
                  <Tag
                    color={
                      a.availableRooms === 0
                        ? "green"
                        : a.availableRooms === a.totalRooms
                          ? "default"
                          : "geekblue"
                    }
                    className="!m-0"
                  >
                    {a.availableRooms === 0
                      ? "เต็ม"
                      : `ว่าง ${a.availableRooms} ห้อง`}
                  </Tag>
                }
                actions={[
                  <Link key="rooms" to={`/apartments/${a.id}/rooms`}>
                    <Button type="text" icon={<ApartmentOutlined />}>
                      ห้อง
                    </Button>
                  </Link>,
                  <Link key="finance" to={`/apartments/${a.id}/finance`}>
                    <Button type="text" icon={<DollarCircleOutlined />}>
                      การเงิน
                    </Button>
                  </Link>,
                  <Link key="bill-template" to={`/apartments/${a.id}/bill-template`}>
                    <Button type="text" icon={<FileTextOutlined />}>
                      บิล
                    </Button>
                  </Link>,
                  <Dropdown
                    key="more"
                    trigger={["click"]}
                    menu={{
                      items: [
                        {
                          key: "edit",
                          icon: <EditOutlined />,
                          label: "แก้ไขหอพัก",
                          onClick: () => openEdit(a),
                        },
                        { type: "divider" },
                        {
                          key: "delete",
                          icon: <DeleteOutlined />,
                          label: "ลบหอพัก",
                          danger: true,
                          onClick: () => handleDelete(a),
                        },
                      ],
                    }}
                  >
                    <Button type="text" icon={<MoreOutlined />}>
                      เพิ่มเติม
                    </Button>
                  </Dropdown>,
                ]}
              >
                <div className="space-y-3">
                  <div>
                    <div className="mb-1 flex items-center justify-between text-xs text-slate-500">
                      <span>อัตราการเข้าพัก</span>
                      <span className="font-semibold text-slate-700">
                        {occupied}/{a.totalRooms} ({occupancy}%)
                      </span>
                    </div>
                    <Progress
                      percent={occupancy}
                      showInfo={false}
                      strokeColor={{ from: "#1e5a8a", to: "#0f766e" }}
                      size="small"
                    />
                  </div>

                  <div className="grid grid-cols-2 gap-2 rounded-lg bg-slate-50 p-3 text-xs">
                    <div>
                      <div className="text-slate-500">ค่าเช่า/ห้อง</div>
                      <div className="font-semibold text-slate-800">
                        {a.monthlyRate > 0 ? thb.format(a.monthlyRate) : "—"}
                      </div>
                    </div>
                    <div>
                      <div className="text-slate-500">รายได้คาดการณ์</div>
                      <div className="font-semibold text-[#0f766e]">
                        {expected > 0 ? thb.format(expected) : "—"}
                      </div>
                    </div>
                    <div className="col-span-2 flex items-center gap-1 text-[11px] text-slate-400">
                      <DollarCircleOutlined />
                      <span>
                        ศักยภาพเต็ม:{" "}
                        {potential > 0 ? thb.format(potential) : "—"}/เดือน
                      </span>
                    </div>
                  </div>

                  <div className="flex items-center gap-4 text-xs text-slate-600">
                    <span className="inline-flex items-center gap-1">
                      <ExperimentOutlined className="text-sky-600" />
                      <span className="text-slate-400">น้ำ</span>
                      <span className="font-semibold">
                        {a.waterRate > 0
                          ? `${thbUnit.format(a.waterRate)}/หน่วย`
                          : "—"}
                      </span>
                    </span>
                    <span className="inline-flex items-center gap-1">
                      <ThunderboltOutlined className="text-amber-500" />
                      <span className="text-slate-400">ไฟ</span>
                      <span className="font-semibold">
                        {a.electricRate > 0
                          ? `${thbUnit.format(a.electricRate)}/หน่วย`
                          : "—"}
                      </span>
                    </span>
                  </div>

                  {a.address ? (
                    <Paragraph
                      className="!mb-0 text-xs text-slate-500"
                      ellipsis={{ rows: 1 }}
                    >
                      {a.address}
                    </Paragraph>
                  ) : null}
                </div>
              </Card>
            );
          })}
        </div>
      )}

      <Modal
        open={open}
        title={editing ? "แก้ไขหอพัก" : "เพิ่มหอพัก"}
        onCancel={() => {
          setOpen(false);
          setEditing(null);
        }}
        onOk={handleSubmit}
        okText={editing ? "บันทึก" : "สร้าง"}
        cancelText="ยกเลิก"
        confirmLoading={saving}
        // forceRender: mount the Form on page load instead of lazily on first
        // open. AntD's default lazy rendering means the very first openEdit()
        // calls form.setFieldsValue() against a not-yet-mounted Form, then
        // initialValues clobbers those values when the Form finally mounts.
        // forceRender keeps the Form alive so setFieldsValue always wins.
        // Do NOT add destroyOnClose — same reason in reverse.
        forceRender
      >
        <Form
          form={form}
          layout="vertical"
          initialValues={{
            monthlyRate: 0,
            waterRate: 0,
            electricRate: 0,
          }}
          preserve={false}
        >
          <Form.Item
            name="name"
            label="ชื่อหอพัก"
            rules={[{ required: true, message: "กรุณากรอกชื่อหอพัก" }]}
          >
            <Input placeholder="เช่น สบายหอ ลาดพร้าว" />
          </Form.Item>
          <Form.Item name="address" label="ที่อยู่">
            <Input placeholder="ที่อยู่หอพัก (ไม่บังคับ)" />
          </Form.Item>

          <Form.Item
            name="monthlyRate"
            label="ค่าเช่าต่อห้อง/เดือน (บาท)"
            rules={[
              {
                type: "number",
                min: 0,
                message: "ค่าเช่าต้องไม่ติดลบ",
              },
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
          <Row gutter={12}>
            <Col xs={24} sm={12}>
              <Form.Item
                name="waterRate"
                label="ค่าน้ำต่อหน่วย (บาท/m³)"
                rules={[
                  {
                    type: "number",
                    min: 0,
                    message: "ค่าน้ำต้องไม่ติดลบ",
                  },
                ]}
              >
                <InputNumber
                  min={0}
                  step={0.5}
                  className="!w-full"
                  addonAfter="บาท"
                  placeholder="เช่น 18"
                />
              </Form.Item>
            </Col>
            <Col xs={24} sm={12}>
              <Form.Item
                name="electricRate"
                label="ค่าไฟต่อหน่วย (บาท/kWh)"
                rules={[
                  {
                    type: "number",
                    min: 0,
                    message: "ค่าไฟต้องไม่ติดลบ",
                  },
                ]}
              >
                <InputNumber
                  min={0}
                  step={0.5}
                  className="!w-full"
                  addonAfter="บาท"
                  placeholder="เช่น 8"
                />
              </Form.Item>
            </Col>
          </Row>
          <Form.Item name="description" label="รายละเอียด">
            <Input.TextArea
              rows={3}
              placeholder="หมายเหตุหรือรายละเอียดเพิ่มเติม (ไม่บังคับ)"
            />
          </Form.Item>
        </Form>
      </Modal>
    </div>
  );
}
