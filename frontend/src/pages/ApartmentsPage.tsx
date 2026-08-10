import {
  ArrowRightOutlined,
  DeleteOutlined,
  DollarCircleOutlined,
  EditOutlined,
  ExperimentOutlined,
  MoreOutlined,
  PlusOutlined,
  ThunderboltOutlined,
} from "@ant-design/icons";
import {
  App as AntApp,
  Button,
  Card,
  Col,
  Divider,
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
  Switch,
  Tag,
  Typography,
} from "antd";
import { useEffect, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import {
  apartments,
  type Apartment,
  type CreateApartmentInput,
} from "../lib/apartments";
import { lineSettingsApi, type LineSettings } from "../lib/lineSettings";
import { useApartmentLogos } from "../lib/useApartmentLogos";
import { ApartmentLogo } from "../components/ApartmentLogo";

const { Title, Paragraph } = Typography;

type FormValues = {
  name: string;
  address?: string;
  description?: string;
  monthlyRate?: number;
  waterRate?: number;
  electricRate?: number;
  dueDay?: number;
  penaltyPerDay?: number;
  penaltyEnabled?: boolean;
  autoReminderEnabled?: boolean;
  dueDateChangeLimit?: number;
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
  const { message, modal } = AntApp.useApp();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const [items, setItems] = useState<Apartment[] | null>(null);
  // LINE bot status per apartment, fetched lazily after apartments load.
  // Missing entries render as a neutral dot rather than blocking the UI.
  const [lineByApt, setLineByApt] = useState<Record<string, LineSettings | undefined>>({});
  // Logos live on the shared apartment profile — one shared hook so the cards
  // here and the sidebar switcher can't drift apart again.
  const logoByApt = useApartmentLogos(items);
  const [open, setOpen] = useState(false);
  const [editing, setEditing] = useState<Apartment | null>(null);
  const [saving, setSaving] = useState(false);
  const [form] = Form.useForm<FormValues>();

  useEffect(() => {
    let alive = true;
    apartments
      .list()
      .then((list) => {
        if (!alive) return;
        setItems(list);
        // Fan out: fetch LINE settings for each apartment in parallel.
        // Failures are silent — the dot just renders neutral. We don't
        // block the cards waiting for these.
        for (const a of list) {
          lineSettingsApi
            .fetch(a.id)
            .then((s) => {
              if (!alive) return;
              setLineByApt((prev) => ({ ...prev, [a.id]: s }));
            })
            .catch(() => {
              /* keep undefined → renders as neutral */
            });
        }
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

  // Deep links from the apartment switcher: ?create=1 opens the create modal,
  // ?edit=<id> opens the edit modal for that apartment (once items load).
  useEffect(() => {
    const wantsCreate = searchParams.get("create") === "1";
    const editId = searchParams.get("edit");
    if (wantsCreate) {
      openCreate();
      searchParams.delete("create");
      setSearchParams(searchParams, { replace: true });
    } else if (editId && items) {
      const target = items.find((x) => x.id === editId);
      if (target) openEdit(target);
      searchParams.delete("edit");
      setSearchParams(searchParams, { replace: true });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [searchParams, items]);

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
      // Defaults match the backend constants — show them so owners
      // editing for the first time see "5" / "100" instead of an
      // empty field even on legacy apartments without these fields.
      dueDay: a.dueDay ?? 5,
      penaltyPerDay: a.penaltyPerDay ?? 100,
      penaltyEnabled: a.penaltyEnabled ?? true,
      autoReminderEnabled: a.autoReminderEnabled ?? true,
      dueDateChangeLimit: a.dueDateChangeLimit ?? 1,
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
        dueDay: values.dueDay ?? 5,
        penaltyPerDay: values.penaltyPerDay ?? 100,
        penaltyEnabled: values.penaltyEnabled ?? true,
        autoReminderEnabled: values.autoReminderEnabled ?? true,
        dueDateChangeLimit: values.dueDateChangeLimit ?? 1,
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
          <Title level={3} className="!mb-1 font-display">
            หอพักของฉัน
          </Title>
          <Paragraph className="!mb-0 text-slate-600">
            เลือกหอพักเพื่อเข้าจัดการ หรือเพิ่มหอพักใหม่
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
            // Occupancy health color: green when nearly full (revenue),
            // amber when half empty (attention), red when mostly vacant
            // (urgent). Empty buildings (0 rooms set up yet) stay neutral.
            const occupancyColor =
              a.totalRooms === 0
                ? '#94a3b8' // slate — no rooms yet, neutral
                : occupancy >= 80
                  ? '#16a34a' // green
                  : occupancy >= 50
                    ? '#f59e0b' // amber
                    : '#ef4444' // red — < 50% vacant is concerning
            return (
              <Card
                key={a.id}
                hoverable
                onClick={() => navigate(`/apartments/${a.id}`)}
                className="cursor-pointer border-slate-200 shadow-sm transition-shadow hover:shadow-md"
                title={
                  <Space size={8}>
                    <ApartmentLogo name={a.name} logoUrl={logoByApt[a.id]} size={30} />
                    <span>{a.name}</span>
                    {/* LINE health dot — green/amber/gray. Tooltip explains
                        what each color means without needing a click. */}
                    {(() => {
                      const s = lineByApt[a.id];
                      if (!s) return null;
                      const ready = s.hasAccessToken && s.hasChannelSecret;
                      const color = !ready
                        ? '#94a3b8'
                        : s.enabled
                          ? '#16a34a'
                          : '#f59e0b';
                      const tip = !ready
                        ? 'LINE: ยังไม่ได้ตั้งค่า'
                        : s.enabled
                          ? 'LINE: พร้อมใช้งาน'
                          : 'LINE: ตั้งค่าแล้วแต่ปิดอยู่';
                      return (
                        <span
                          title={tip}
                          aria-label={tip}
                          className="inline-block h-2 w-2 rounded-full"
                          style={{ backgroundColor: color }}
                        />
                      );
                    })()}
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
                actions={(() => {
                  // The full section menu now lives inside the apartment
                  // workspace — the card only needs "open" plus owner-level
                  // edit/delete. stopPropagation keeps these off the card's
                  // navigate-to-overview click.
                  const acts = [
                    <Button
                      key="open"
                      type="text"
                      className="!font-medium !text-[#1e5a8a]"
                      icon={<ArrowRightOutlined />}
                      onClick={(e) => {
                        e.stopPropagation();
                        navigate(`/apartments/${a.id}`);
                      }}
                    >
                      เปิดหอพัก
                    </Button>,
                  ];
                  const menuItems = [
                    // "แก้ไขข้อมูลหอพัก" — Owner + CoOwner only. Missing
                    // myRole = unknown = HIDE (never expose privileged actions
                    // when we can't verify the role).
                    ...(a.myRole === "owner" || a.myRole === "co_owner"
                      ? [{
                          key: "edit",
                          icon: <EditOutlined />,
                          label: "แก้ไขข้อมูลหอพัก",
                          onClick: () => openEdit(a),
                        }]
                      : []),
                    // "ลบหอพัก" — Owner ONLY, now behind a confirm dialog.
                    ...(a.myRole === "owner"
                      ? [{
                          key: "delete",
                          icon: <DeleteOutlined />,
                          label: "ลบหอพัก",
                          danger: true,
                          onClick: () =>
                            modal.confirm({
                              title: `ลบหอพัก “${a.name}” ?`,
                              content:
                                "ข้อมูลห้องและบิลที่เกี่ยวข้องจะถูกลบไปด้วย และไม่สามารถกู้คืนได้",
                              okText: "ลบหอพัก",
                              okButtonProps: { danger: true },
                              cancelText: "ยกเลิก",
                              onOk: () => handleDelete(a),
                            }),
                        }]
                      : []),
                  ];
                  if (menuItems.length > 0) {
                    acts.push(
                      <Dropdown
                        key="more"
                        trigger={["click"]}
                        menu={{ items: menuItems }}
                      >
                        <Button
                          type="text"
                          icon={<MoreOutlined />}
                          aria-label="ตัวเลือกเพิ่มเติม"
                          onClick={(e) => e.stopPropagation()}
                        />
                      </Dropdown>,
                    );
                  }
                  return acts;
                })()}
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
                      strokeColor={occupancyColor}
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
            dueDay: 5,
            penaltyPerDay: 100,
            penaltyEnabled: true,
            autoReminderEnabled: true,
            dueDateChangeLimit: 1,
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
          <Divider className="!my-3 !text-xs !text-slate-500">
            กำหนดชำระ &amp; ค่าปรับล่าช้า
          </Divider>
          <Row gutter={12}>
            <Col xs={24} sm={8}>
              <Form.Item
                name="dueDay"
                label="ครบกำหนดวันที่"
                tooltip="วันของเดือนถัดไปที่ผู้เช่าต้องชำระ (1–28)"
              >
                <InputNumber
                  min={1}
                  max={28}
                  step={1}
                  className="!w-full"
                  addonAfter="ของเดือน"
                  placeholder="5"
                />
              </Form.Item>
            </Col>
            <Col xs={24} sm={10}>
              <Form.Item
                name="penaltyPerDay"
                label="ค่าปรับล่าช้า"
                rules={[
                  {
                    type: "number",
                    min: 0,
                    message: "ค่าปรับต้องไม่ติดลบ",
                  },
                ]}
              >
                <InputNumber
                  min={0}
                  step={10}
                  className="!w-full"
                  addonAfter="บาท/วัน"
                  placeholder="100"
                />
              </Form.Item>
            </Col>
            <Col xs={24} sm={6}>
              <Form.Item
                name="penaltyEnabled"
                label="เปิดใช้งาน"
                valuePropName="checked"
                tooltip="ปิดสวิตช์เมื่อต้องการระงับการคิดค่าปรับชั่วคราว"
              >
                <Switch checkedChildren="เปิด" unCheckedChildren="ปิด" />
              </Form.Item>
            </Col>
          </Row>
          <Form.Item
            name="dueDateChangeLimit"
            label="สิทธิ์ขอเลื่อนวันชำระ (อนุมัติได้ต่อเดือน)"
            tooltip="นับเฉพาะคำขอที่อนุมัติ — ถ้าปฏิเสธ ผู้เช่ายังขอใหม่ได้ เมื่ออนุมัติครบตามจำนวนนี้ ระบบ AI จะไม่รับคำขอเพิ่มในเดือนนั้นและแจ้งเรื่องค่าปรับให้ผู้เช่าทราบ"
            extra="0 = ปิดรับคำขอเลื่อนวันชำระ"
          >
            <InputNumber
              min={0}
              max={31}
              step={1}
              className="!w-full sm:!w-56"
              addonAfter="ครั้ง/เดือน"
              placeholder="1"
            />
          </Form.Item>
          <Form.Item
            name="autoReminderEnabled"
            label="แจ้งเตือนอัตโนมัติทาง LINE (ทุกวันที่ค้างชำระ)"
            valuePropName="checked"
            tooltip="ส่งข้อความเตือนผู้เช่าที่ผูก LINE ไว้ทุกวันที่บิลค้างชำระ (วันละ 1 ครั้ง เฉพาะบิลที่คิดค่าปรับ) ระหว่าง 9:00–21:00 น."
            extra="ระบบจะส่งเฉพาะผู้เช่าที่เชื่อม LINE แล้ว และไม่ส่งซ้ำในวันเดียวกัน"
          >
            <Switch checkedChildren="เปิด" unCheckedChildren="ปิด" />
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
  );
}
