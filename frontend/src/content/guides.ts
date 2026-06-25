/**
 * How-to guides (คู่มือการใช้งาน) — hand-authored, step-by-step help content
 * rendered at /blog/guide/:slug by GuidePage. Kept separate from the generated
 * SEO articles in seo.data.ts: guides have a richer model (location trail,
 * numbered steps, notes, and annotated SVG illustrations from GuideArt).
 *
 * Each step's optional `art` is a GuideArt id (see GuideArt.tsx). When the slug
 * list changes, also update scripts/prerender.mjs and public/sitemap.xml.
 */
import { GENERATED_GUIDES } from './guides.data'
import type { FaqItem } from './seo'

export type GuideNote = { kind: 'tip' | 'warn' | 'info'; text: string }

export type GuideStep = {
  title: string
  body: string[]
  bullets?: string[]
  note?: GuideNote
  /** Real screenshot path (under /screenshots/guides/) shown for this step. */
  img?: string
  imgAlt?: string
  /** GuideArt diagram id — used only for steps on EXTERNAL screens we can't
   *  screenshot (the LINE Developers Console / OA Manager). */
  art?: string
}

export type GuideContent = {
  title: string
  metaDescription: string
  h1: string
  intro: string
  /** Who can do this / prerequisites (optional). */
  whoFor?: string
  /** Breadcrumb of where the feature lives in the app, exact menu labels. */
  location: string[]
  /** Real screenshot shown right under the intro (filename in /screenshots/guides/). */
  heroImg?: string
  heroImgAlt?: string
  /** Diagram shown under the intro (fallback when there is no heroImg). */
  heroArt?: string
  steps: GuideStep[]
  faq: FaqItem[]
  keyTakeaway: string
}

export type GuideCategory = 'start' | 'rooms' | 'docs' | 'line'

export const GUIDE_CATEGORIES: { key: GuideCategory; label: string; desc: string }[] = [
  { key: 'start', label: 'เริ่มต้นใช้งาน', desc: 'สมัคร สร้างหอ และเติมเครดิต' },
  { key: 'rooms', label: 'ห้องพักและการเงิน', desc: 'จัดการห้อง รายรับ และประวัติบิล' },
  { key: 'docs', label: 'ออกบิลและเอกสาร', desc: 'บิลรายเดือน บิลแรกเข้า และใบจอง' },
  { key: 'line', label: 'LINE และผู้เช่า', desc: 'เชื่อม LINE ผู้ช่วย AI ตรวจสลิป และคำขอผู้เช่า' },
]

export type Guide = {
  slug: string
  /** Short label for cards / nav / footer. */
  navTitle: string
  category: GuideCategory
  /** Emoji shown on the guide card. */
  icon: string
  content: GuideContent
}

const LINE_SETUP: Guide = {
    slug: 'line-setup',
    navTitle: 'เชื่อมต่อ LINE Official Account',
    category: 'line',
    icon: '🟢',
    content: {
      title: 'วิธีเชื่อมต่อ LINE Official Account',
      metaDescription:
        'คู่มือเชื่อมต่อ LINE Official Account กับสบายหอ ทีละขั้นตอน: เอา Channel Access Token และ Channel Secret จาก LINE Developers Console ตั้งค่า Webhook URL ปิด Auto-reply และทดสอบการเชื่อมต่อ',
      h1: 'เชื่อมต่อ LINE Official Account กับสบายหอ',
      intro:
        'เชื่อมต่อ LINE Official Account (LINE OA) ของหอพักเข้ากับสบายหอ เพื่อส่งบิลและเปิดผู้ช่วย AI ให้ผู้เช่าได้ ทำตามทีละขั้นตอน ใช้เวลาประมาณ 10 นาที ทำครั้งเดียวจบ',
      whoFor: 'เฉพาะ "เจ้าของ" และ "เจ้าของร่วม" เท่านั้นที่แก้ไข Channel Credentials ได้ · ต้องมี LINE Official Account ของหอพักก่อน (สร้างฟรีที่ LINE)',
      location: ['เปิดหอพักของคุณ', 'เมนู "LINE และผู้เช่า"', 'ตั้งค่า LINE'],
      heroImg: 'line-settings.jpg',
      heroImgAlt: 'หน้าตั้งค่า LINE ของสบายหอ',
      steps: [
        {
          title: 'สร้าง Provider และ Channel แบบ Messaging API',
          body: [
            'เปิด LINE Developers Console (developers.line.biz/console) เข้าสู่ระบบด้วยบัญชี LINE ของคุณ จากนั้นสร้าง "Provider" (ชื่อผู้ให้บริการ เช่น ชื่อหอ) แล้วกดเพิ่ม Channel ใหม่',
            'เลือกประเภท Channel เป็น "Messaging API" เท่านั้น กรอกชื่อและรายละเอียดของหอ แล้วกด Create',
          ],
          note: { kind: 'info', text: 'ถ้ายังไม่มี LINE Official Account ระบบจะสร้าง LINE OA ให้พร้อมกับ Channel นี้โดยอัตโนมัติ' },
          art: 'line-create-channel',
        },
        {
          title: 'คัดลอก Channel Secret จากแท็บ Basic settings',
          body: [
            'เข้าไปที่ Channel ที่เพิ่งสร้าง เปิดแท็บ "Basic settings" เลื่อนหาช่อง "Channel secret" แล้วกดคัดลอก',
            'พักไว้ก่อน เดี๋ยวเรานำไปวางในหน้า "ตั้งค่า LINE" ของสบายหอในขั้นตอนถัดไป',
          ],
          art: 'line-channel-secret',
        },
        {
          title: 'สร้างและคัดลอก Channel Access Token',
          body: [
            'เปิดแท็บ "Messaging API" ในหน้า Channel เดียวกัน เลื่อนลงไปที่ส่วน "Channel access token" แล้วกด "Issue" เพื่อสร้าง token (ถ้ามีอยู่แล้วให้คัดลอกของเดิม)',
            'คัดลอก token ทั้งสตริง (เป็นข้อความยาวๆ) เก็บไว้',
          ],
          note: { kind: 'warn', text: 'Channel Access Token และ Channel Secret เป็นความลับ อย่าส่งให้คนอื่น ใครได้ไปจะส่งข้อความในนามหอของคุณได้' },
          art: 'line-access-token',
        },
        {
          title: 'วาง Token และ Secret ในหน้า "ตั้งค่า LINE" แล้วกดบันทึก',
          body: [
            'กลับมาที่สบายหอ เปิดหอพักของคุณ ไปที่เมนู "LINE และผู้เช่า" → "ตั้งค่า LINE" ในการ์ด "🔑 Channel credentials"',
            'วาง Channel Access Token ลงในช่อง "Channel Access Token" และวาง Channel Secret ลงในช่อง "Channel Secret" จากนั้นกด "บันทึก"',
          ],
          img: 'line-credentials.jpg',
          imgAlt: 'การ์ด Channel credentials ในหน้าตั้งค่า LINE ของสบายหอ',
        },
        {
          title: 'คัดลอก Webhook URL ไปวางใน LINE Console แล้วเปิด Use webhook',
          body: [
            'ในหน้าเดียวกัน เลื่อนไปที่การ์ด "🌐 Webhook URL" กด "คัดลอก"',
            'กลับไปที่ LINE Developers Console → แท็บ "Messaging API" → ช่อง "Webhook URL" วาง URL ที่คัดลอกมา กด Update แล้วเปิดสวิตช์ "Use webhook" ให้เป็นสีเขียว',
          ],
          note: { kind: 'tip', text: 'ในหน้า LINE Console มีปุ่ม "Verify" กดเพื่อตรวจว่า Webhook ใช้งานได้ — ควรขึ้น Success' },
          img: 'line-webhook.jpg',
          imgAlt: 'การ์ด Webhook URL ในหน้าตั้งค่า LINE ของสบายหอ',
        },
        {
          title: 'ปิด Auto-reply ใน LINE Official Account Manager',
          body: [
            'เปิด LINE Official Account Manager (manager.line.biz) เลือกหอของคุณ ไปที่ "การตั้งค่า" → "การตอบกลับ" (Response settings)',
            'ปิด "การตอบกลับอัตโนมัติ" (Auto-reply messages) และเปิดโหมด "แชท" (Chat) เพื่อให้ระบบสบายหอรับ-ส่งข้อความกับผู้เช่าได้',
          ],
          note: { kind: 'warn', text: 'ถ้าไม่ปิด Auto-reply ระบบตอบกลับของ LINE จะตอบชนกับระบบจองรหัส/ผู้ช่วย AI ของสบายหอ ทำให้ทำงานผิดพลาด' },
          art: 'line-autoreply',
        },
        {
          title: 'กด "ทดสอบเชื่อมต่อ" และเปิดใช้งาน',
          body: [
            'กลับมาที่หน้า "ตั้งค่า LINE" ของสบายหอ กดปุ่ม "ทดสอบเชื่อมต่อ" ถ้าเชื่อมต่อสำเร็จจะขึ้นการ์ด "✅ ผลการทดสอบ" พร้อมชื่อบอท (Display Name) และ Basic ID',
            'สุดท้ายเปิดสวิตช์ "เปิดใช้งานสำหรับหอพักนี้" แล้วกด "บันทึก" — ตอนนี้พร้อมส่งบิลและรับข้อความผู้เช่าทาง LINE แล้ว',
          ],
          img: 'line-test.jpg',
          imgAlt: 'การ์ดผลการทดสอบการเชื่อมต่อ LINE สำเร็จ',
        },
      ],
      faq: [
        {
          q: 'ทำไมกดทดสอบแล้วขึ้นว่าเชื่อมต่อไม่สำเร็จ?',
          a: 'ส่วนใหญ่เกิดจากวาง Channel Access Token หรือ Channel Secret ผิด/ไม่ครบ ลองคัดลอกใหม่ทั้งสตริงแล้วบันทึกอีกครั้ง และตรวจว่าได้เปิด "Use webhook" ใน LINE Console แล้ว',
        },
        {
          q: 'ผู้เช่าจะได้รับบิลทาง LINE ได้อย่างไร?',
          a: 'ผู้เช่าต้องเพิ่มเพื่อน LINE OA ของหอก่อน แล้วเชื่อมบัญชีเข้ากับห้องในหน้า "ผู้ใช้ LINE" จากนั้นเวลาออกบิลคุณจะเลือกส่งทาง LINE ได้',
        },
        {
          q: 'จำเป็นต้องปิด Auto-reply จริงไหม?',
          a: 'จำเป็น ถ้าไม่ปิด LINE จะส่งข้อความตอบกลับอัตโนมัติแทรกขึ้นมา ทำให้ผู้ช่วย AI และระบบยืนยันตัวตนของสบายหอทำงานผิดพลาด',
        },
        {
          q: 'ผู้จัดการ (ไม่ใช่เจ้าของ) ตั้งค่า LINE ได้ไหม?',
          a: 'ดูได้แต่แก้ Channel Credentials ไม่ได้ เฉพาะ "เจ้าของ" และ "เจ้าของร่วม" เท่านั้นที่กรอก/แก้ Token และ Secret ได้ เพื่อความปลอดภัย',
        },
      ],
      keyTakeaway:
        'เอา Channel Access Token + Channel Secret จาก LINE Developers Console มาใส่ในหน้า "ตั้งค่า LINE" วาง Webhook URL กลับไปที่ LINE และเปิด Use webhook ปิด Auto-reply แล้วกดทดสอบ — เชื่อมครั้งเดียวใช้ได้ตลอด',
    },
}

// Flagship LINE guide (hand-authored, with the multi-step console diagrams)
// first, then the 13 feature guides drafted by the content workflow.
export const GUIDES: Guide[] = [LINE_SETUP, ...GENERATED_GUIDES]

export function getGuide(slug: string): Guide | undefined {
  return GUIDES.find((g) => g.slug === slug)
}

export function guidesByCategory(cat: GuideCategory): Guide[] {
  return GUIDES.filter((g) => g.category === cat)
}
