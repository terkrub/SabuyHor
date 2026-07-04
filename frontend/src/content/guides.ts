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

// Lease-contract guide (hand-authored — the module ships after the generated
// batch, so its content + real screenshots live here rather than guides.data.ts).
const LEASE_CONTRACTS: Guide = {
  slug: 'lease-contracts',
  navTitle: 'สัญญาเช่า + เซ็นออนไลน์',
  category: 'docs',
  icon: '📄',
  content: {
    title: 'วิธีทำสัญญาเช่าและให้ผู้เช่าเซ็นออนไลน์ผ่าน LINE',
    metaDescription:
      'คู่มือออกสัญญาเช่าห้องพักในสบายหอ ตั้งค่าข้อสัญญาภาษาไทยมาตรฐาน ใส่ลายเซ็นผู้ให้เช่า ออกสัญญาให้แต่ละห้อง ส่งให้ผู้เช่าเซ็นด้วยลายมือชื่ออิเล็กทรอนิกส์ผ่าน LINE และติดตามสถานะการเซ็น พร้อมเตือนก่อนสัญญาหมดอายุ',
    h1: 'ทำสัญญาเช่า + ให้ผู้เช่าเซ็นออนไลน์ผ่าน LINE',
    intro:
      'สบายหอช่วยคุณออก "สัญญาเช่าห้องพัก" ที่ปรับแต่งเองได้ ส่งลิงก์ให้ผู้เช่าอ่านและเซ็นชื่อด้วยนิ้วบนมือถือผ่าน LINE แล้วเก็บสัญญาที่เซ็นแล้วไว้ในระบบ ดูย้อนหลังได้ว่าห้องไหนเซ็นแล้ว-ยังไม่เซ็น พร้อมเตือนอัตโนมัติก่อนสัญญาหมดอายุ ไม่ต้องพิมพ์กระดาษ ไม่ต้องนัดเจอ',
    whoFor:
      'ตั้งค่าเทมเพลตและลายเซ็นผู้ให้เช่า ทำได้เฉพาะ "เจ้าของ" และ "เจ้าของร่วม" · การออกและส่งสัญญา "ผู้จัดการ" ก็ทำได้ · การส่งสัญญาทาง LINE ฟรี ไม่เสียเครดิต',
    location: ['เปิดหอพักของคุณ', 'กลุ่มเมนู "เอกสาร"', 'สัญญาเช่า / ตั้งค่าสัญญาเช่า'],
    heroImg: 'lease-contracts.jpg',
    heroImgAlt: 'หน้าสัญญาเช่าของสบายหอ แสดงรายการสัญญาและสถานะการเซ็น',
    steps: [
      {
        title: 'เปิดเมนู "ตั้งค่าสัญญาเช่า" เพื่อตั้งค่าครั้งแรก',
        body: [
          'ในแถบเมนูซ้าย กลุ่ม "เอกสาร" กด "ตั้งค่าสัญญาเช่า" ระบบเตรียมสัญญาเช่าห้องพักมาตรฐานภาษาไทยไว้ให้แล้ว (12 ข้อ) — คุณแก้ไข เพิ่ม หรือลบข้อไหนก็ได้',
          'ด้านขวาจะมี "ตัวอย่างสัญญา" แสดงสดตามที่คุณแก้ ทางซ้ายเป็นช่องแก้ไข',
        ],
        note: { kind: 'tip', text: 'ตั้งค่าครั้งเดียวใช้กับทุกห้อง เวลาออกสัญญาจริงระบบจะดึงชื่อผู้เช่า ค่าเช่า ห้อง มาเติมให้อัตโนมัติ' },
        img: 'lease-template.jpg',
        imgAlt: 'หน้าตั้งค่าสัญญาเช่า ช่องแก้ไขทางซ้ายและตัวอย่างสัญญาทางขวา',
      },
      {
        title: 'กรอกข้อมูลหัวสัญญา (ชื่อหอ ที่อยู่ โลโก้)',
        body: [
          'ในการ์ด "🏠 ข้อมูลหัวสัญญา" กรอกชื่อเอกสาร ชื่อหอพัก และที่อยู่ที่จะแสดงบนหัวสัญญา',
          'อัปโหลดโลโก้ได้ถ้าต้องการ (ไม่บังคับ) ข้อมูลเหล่านี้จะขึ้นด้านบนของสัญญาทุกฉบับ',
        ],
        img: 'lease-head.jpg',
        imgAlt: 'การ์ดข้อมูลหัวสัญญา',
      },
      {
        title: 'ตั้งเงื่อนไข: ระยะเวลาสัญญาและข้อความค่าปรับ',
        body: [
          'ในการ์ด "⚙️ เงื่อนไขสัญญา" ตั้ง "ระยะเวลาสัญญาเริ่มต้น" (เช่น 12 เดือน) — เป็นค่าตั้งต้นตอนออกสัญญา เปลี่ยนรายฉบับได้ภายหลัง',
          'ช่อง "ข้อความค่าปรับ" คือข้อความที่จะไปแทนตัวแปร {ค่าปรับ} ในข้อสัญญา เช่น "ค่าปรับวันละ 100 บาท"',
        ],
        img: 'lease-terms.jpg',
        imgAlt: 'การ์ดเงื่อนไขสัญญา ตั้งจำนวนเดือนและข้อความค่าปรับ',
      },
      {
        title: 'แก้ไขข้อสัญญา — เพิ่ม ลบ หรือสลับลำดับได้',
        body: [
          'ในการ์ด "📋 ข้อสัญญา" แก้หัวข้อและเนื้อหาของแต่ละข้อได้อิสระ ปุ่มลูกศรใช้เลื่อนลำดับ ปุ่มถังขยะใช้ลบ และ "เพิ่มข้อ" เพื่อเพิ่มข้อใหม่',
          'ในเนื้อหาใส่ "ตัวแปร" ในวงเล็บปีกกาได้ เช่น {ชื่อผู้เช่า} {ห้อง} {ค่าเช่า} {เงินประกัน} {วันเริ่มสัญญา} {วันสิ้นสุดสัญญา} เวลาออกสัญญาระบบจะแทนค่าจริงให้อัตโนมัติ',
        ],
        note: { kind: 'info', text: 'ตัวแปรที่ใช้ได้ทั้งหมดแสดงเป็นป้ายอยู่เหนือรายการข้อสัญญา แตะคัดลอกไปวางในเนื้อหาได้เลย' },
        img: 'lease-clauses.jpg',
        imgAlt: 'ตัวแก้ไขข้อสัญญา พร้อมป้ายตัวแปรที่ใช้ได้',
      },
      {
        title: 'เซ็นลายเซ็นผู้ให้เช่า (เซ็นครั้งเดียว ใช้ทุกฉบับ)',
        body: [
          'ในการ์ด "✍️ ลายเซ็นผู้ให้เช่า" กรอกชื่อผู้ให้เช่าที่จะพิมพ์ใต้ลายเซ็น แล้วเซ็นชื่อด้วยเมาส์หรือนิ้วในกรอบ',
          'ลายเซ็นนี้จะถูกประทับลงสัญญาทุกฉบับที่คุณออกโดยอัตโนมัติ ในฐานะ "ผู้ให้เช่า" — เซ็นครั้งเดียวพอ',
        ],
        note: { kind: 'warn', text: 'ต้องมีลายเซ็นผู้ให้เช่าก่อน ถึงจะออกสัญญาได้ — ถ้ายังไม่เซ็น ระบบจะเตือนตอนกดออกสัญญา' },
        img: 'lease-signature.jpg',
        imgAlt: 'การ์ดลายเซ็นผู้ให้เช่า มีช่องชื่อและกรอบเซ็นชื่อ',
      },
      {
        title: 'เปิดแจ้งเตือนก่อนสัญญาหมดอายุ แล้วกด "บันทึก"',
        body: [
          'ในการ์ด "🔔 แจ้งเตือนก่อนสัญญาหมดอายุ" เปิดสวิตช์ และตั้งจำนวนวันที่จะแจ้งล่วงหน้า (ค่าเริ่มต้น 30 วัน) ระบบจะส่ง LINE เตือนผู้เช่าให้อัตโนมัติ (และเตือนซ้ำอีกครั้ง 7 วันสุดท้าย)',
          'เมื่อตั้งค่าครบแล้ว กดปุ่ม "บันทึก" ที่มุมขวาบน',
        ],
        img: 'lease-reminder.jpg',
        imgAlt: 'การ์ดตั้งค่าแจ้งเตือนก่อนสัญญาหมดอายุ',
      },
      {
        title: 'ตรวจดู "ตัวอย่างสัญญา" ก่อนใช้จริง',
        body: [
          'ทางขวาของหน้าตั้งค่าจะมีตัวอย่างสัญญาแบบเต็ม (ใช้ข้อมูลสมมติ) แสดงสดตามที่คุณแก้ไข ตรวจให้ครบถ้วนสวยงามก่อนออกสัญญาจริง',
          'บนจอมือถือ ตัวอย่างจะอยู่ใต้ช่องแก้ไข แตะ "ดูตัวอย่างสัญญาทันที" เพื่อเปิดดู',
        ],
        img: 'lease-preview.jpg',
        imgAlt: 'ตัวอย่างสัญญาเช่าแบบเต็มในหน้าตั้งค่า',
      },
      {
        title: 'ไปที่เมนู "สัญญาเช่า" แล้วกด "ออกสัญญาใหม่"',
        body: [
          'เปิดเมนู "สัญญาเช่า" (กลุ่มเอกสาร) หน้านี้แสดงสัญญาทุกฉบับพร้อมสถานะ กด "+ ออกสัญญาใหม่" ที่มุมขวาบน',
        ],
        img: 'lease-contracts.jpg',
        imgAlt: 'หน้ารายการสัญญาเช่า มีปุ่มออกสัญญาใหม่',
      },
      {
        title: 'เลือกห้อง ตรวจข้อมูล แล้วออกสัญญา',
        body: [
          'ในหน้าต่าง "ออกสัญญาเช่าใหม่" เลือกห้อง ระบบจะเติมชื่อผู้เช่า เบอร์โทร ค่าเช่า และเงินประกันจากข้อมูลห้องให้อัตโนมัติ',
          'เลือกวันเริ่มสัญญา (ระบบคำนวณวันสิ้นสุดให้ตามจำนวนเดือน) ปรับค่าเช่า/เงินประกัน/ระยะเวลาได้ตามต้องการ แล้วกด "ออกสัญญา"',
        ],
        note: { kind: 'info', text: 'สัญญาที่เพิ่งออกจะอยู่สถานะ "ร่าง" — ยังไม่ส่งให้ผู้เช่า จนกว่าคุณจะกดส่ง' },
        img: 'lease-issue-modal.jpg',
        imgAlt: 'หน้าต่างออกสัญญาใหม่ เลือกห้องและกรอกเงื่อนไข',
      },
      {
        title: 'กด "ส่ง LINE" แล้วเลือกผู้เช่าที่จะรับสัญญา',
        body: [
          'ที่แถวของสัญญา กด "ส่ง LINE" ระบบจะเปิดหน้าต่างให้ "เลือกผู้รับจากผู้ใช้ LINE ของหอพัก" — เลือกผู้เช่าที่แอดเพื่อน LINE OA ของหอไว้',
          'ใส่ข้อความเพิ่มเติมได้ (ไม่บังคับ) แล้วกด "ส่งสัญญา" ผู้เช่าจะได้รับลิงก์สำหรับอ่านและเซ็นสัญญาทาง LINE',
        ],
        note: { kind: 'warn', text: 'เลือกผู้รับให้ถูกคน! ระบบให้คุณเลือกเอง (ไม่ยึดตามห้อง) เพราะบางห้องอาจยังผูกกับผู้เช่าคนเดิมอยู่ — ตรวจว่าเลือกผู้เช่าคนใหม่' },
        img: 'lease-send-modal.jpg',
        imgAlt: 'หน้าต่างส่งสัญญาทาง LINE เลือกผู้รับจากผู้ใช้ LINE ของหอพัก',
      },
      {
        title: 'ผู้เช่าเปิดลิงก์ อ่านสัญญา และเซ็นชื่อบนมือถือ',
        body: [
          'ผู้เช่าจะได้รับข้อความ LINE พร้อมปุ่ม "อ่านและเซ็นสัญญา" กดแล้วจะเปิดสัญญาฉบับเต็มให้อ่านบนมือถือ',
          'อ่านครบแล้ว ผู้เช่าเซ็นชื่อด้วยนิ้วในกรอบ ติ๊กยอมรับเงื่อนไข แล้วกด "ยืนยันการเซ็นสัญญา" — เป็นลายมือชื่ออิเล็กทรอนิกส์ตาม พ.ร.บ.ธุรกรรมทางอิเล็กทรอนิกส์ พ.ศ. 2544',
        ],
        note: { kind: 'tip', text: 'ลิงก์ใช้ได้ 7 วัน ส่งซ้ำได้ฟรีถ้าลิงก์หมดอายุ' },
        img: 'lease-sign-card.jpg',
        imgAlt: 'หน้าเซ็นสัญญาของผู้เช่า มีกรอบเซ็นชื่อ ช่องยอมรับเงื่อนไข และปุ่มยืนยัน',
      },
      {
        title: 'ติดตามสถานะ — ใครเซ็นแล้ว ใครยังไม่เซ็น',
        body: [
          'กลับมาที่หน้า "สัญญาเช่า" ดูสถานะของแต่ละฉบับได้จากป้ายสี: "ร่าง" (ยังไม่ส่ง) · "รอเซ็น" (ส่งแล้ว รอผู้เช่า) · "เซ็นแล้ว" (เขียว) · "ยกเลิก"',
          'กด "ดู" เพื่อเปิดสัญญาฉบับเต็ม ดาวน์โหลด PDF หรือใช้แถบด้านบนกรองเฉพาะสถานะที่ต้องการ',
        ],
        img: 'lease-detail.jpg',
        imgAlt: 'หน้าต่างรายละเอียดสัญญาที่เซ็นแล้ว',
      },
      {
        title: 'เมื่อเซ็นครบ สัญญามีลายเซ็นทั้งสองฝ่าย + หลักฐาน',
        body: [
          'สัญญาที่ผู้เช่าเซ็นแล้วจะมีลายเซ็นทั้ง "ผู้ให้เช่า" (ลายเซ็นที่คุณตั้งไว้) และ "ผู้เช่า" (ที่เพิ่งเซ็น) พร้อมวันที่',
          'ด้านล่างมีบรรทัดหลักฐาน: วันเวลาที่เซ็น หมายเลข IP และรหัสเอกสาร ใช้อ้างอิงได้ว่าใครเซ็นเมื่อไหร่ ดาวน์โหลด PDF เก็บเป็นหลักฐานได้',
        ],
        img: 'lease-signed-block.jpg',
        imgAlt: 'บล็อกลายเซ็นสองฝ่าย ผู้ให้เช่าและผู้เช่า พร้อมวันที่',
      },
    ],
    faq: [
      {
        q: 'ส่งสัญญาทาง LINE เสียเครดิตไหม?',
        a: 'ไม่เสียเครดิต การส่งสัญญาเช่าให้ผู้เช่าเซ็นทาง LINE ฟรี ส่งซ้ำได้ไม่จำกัด (ต่างจากการส่งบิลที่คิดเครดิต)',
      },
      {
        q: 'ทำไมตอนส่งต้องเลือกผู้รับเอง ไม่ดึงตามห้องให้อัตโนมัติ?',
        a: 'เพราะช่วงเปลี่ยนผู้เช่า ห้องอาจยังผูก LINE กับผู้เช่าคนเดิมอยู่ ถ้าดึงอัตโนมัติอาจส่งสัญญาไปผิดคน ระบบจึงให้คุณเลือกผู้เช่าคนใหม่จากรายชื่อผู้ใช้ LINE ของหอเอง เพื่อความถูกต้อง',
      },
      {
        q: 'ลายเซ็นออนไลน์แบบนี้มีผลทางกฎหมายไหม?',
        a: 'การเซ็นด้วยลายมือชื่ออิเล็กทรอนิกส์พร้อมการยอมรับเงื่อนไข และบันทึกวันเวลา IP และรหัสเอกสาร ถือเป็นลายมือชื่ออิเล็กทรอนิกส์ตาม พ.ร.บ.ว่าด้วยธุรกรรมทางอิเล็กทรอนิกส์ พ.ศ. 2544 หากต้องการ คุณยังดาวน์โหลด PDF ไปให้เซ็นด้วยปากกาเพิ่มได้',
      },
      {
        q: 'แก้สัญญาที่ส่งไปแล้วได้ไหม?',
        a: 'สัญญาที่ออกแล้วจะไม่แก้ไขในตัวมันเอง เพื่อให้หลักฐานการเซ็นตรงกับข้อความที่เซ็นเสมอ ถ้าต้องแก้เงื่อนไข ให้ "ยกเลิก" ฉบับเดิมแล้วออกฉบับใหม่ ลิงก์เซ็นของฉบับที่ยกเลิกจะใช้ไม่ได้ทันที',
      },
      {
        q: 'ผู้เช่าต้องแอดเพื่อน LINE OA ของหอก่อนไหม?',
        a: 'ต้องแอดก่อน เพราะระบบส่งลิงก์เซ็นผ่าน LINE OA ของหอ ถ้าผู้เช่ายังไม่ได้แอด ให้สร้างรหัสเชื่อมในหน้าห้องพักให้ผู้เช่าแอดและพิมพ์รหัสก่อน (ดูคู่มือ "เชื่อม LINE ผู้เช่าเข้ากับห้อง")',
      },
    ],
    keyTakeaway:
      'ตั้งค่าเทมเพลตสัญญา + ลายเซ็นผู้ให้เช่าครั้งเดียว จากนั้นออกสัญญาให้แต่ละห้อง (ระบบเติมข้อมูลให้) ส่งลิงก์ให้ผู้เช่าเซ็นทาง LINE ฟรี แล้วติดตามสถานะ "เซ็นแล้ว/รอเซ็น" ในที่เดียว พร้อมเตือนก่อนสัญญาหมดอายุ',
  },
}

// Flagship LINE guide (hand-authored, with the multi-step console diagrams)
// first, then the 13 feature guides drafted by the content workflow, then the
// lease-contract guide (hand-authored — ships after the generated batch).
export const GUIDES: Guide[] = [LINE_SETUP, ...GENERATED_GUIDES, LEASE_CONTRACTS]

export function getGuide(slug: string): Guide | undefined {
  return GUIDES.find((g) => g.slug === slug)
}

export function guidesByCategory(cat: GuideCategory): Guide[] {
  return GUIDES.filter((g) => g.category === cat)
}
