// Auto-detection of fill-in-the-blank spots in an uploaded contract PDF.
//
// Thai contracts mark every blank with a printed run of dot leaders
// ("ชื่อ...........　อายุ....... ปี"), and pdf.js's getTextContent() reports
// every text run with its position — so the blanks are machine-findable. This
// module turns those dotted runs into suggested field boxes so the owner
// doesn't have to hand-place (or even understand) the box editor: one click
// pre-fills the boxes, then they only adjust or delete.
//
// PURE on purpose: no pdf.js import, no Vite-specific worker glue. The caller
// extracts text items (browser: leasePdf.ts; tests: pdfjs-dist legacy build in
// Node) and passes them in — which lets the exact shipping algorithm be
// exercised against a real contract PDF outside a browser.

/** One text run from pdf.js getTextContent(), reduced to what detection needs. */
export type PdfTextItem = {
  str: string
  /** pdf.js transform matrix [a,b,c,d,e,f]; e/f = baseline origin, PDF units,
   *  BOTTOM-left page origin. */
  transform: number[]
  /** Rendered width of the whole run, PDF units. */
  width: number
}

/** A horizontal vector line (or thin filled rect) — a drawn blank. PDF units,
 *  bottom-left origin, same space as text transforms. */
export type PdfLine = { x1: number; x2: number; y: number }
/** A vertical rule — with horizontals, the skeleton of a drawn table. */
export type PdfVLine = { x: number; y1: number; y2: number }
/** A stroked empty rectangle — a drawn write-in box. */
export type PdfBox = { x: number; y: number; w: number; h: number }

export type PdfPageText = {
  page: number // 1-based
  /** Page size in PDF units (viewport at scale 1). */
  pageWidth: number
  pageHeight: number
  items: PdfTextItem[]
  /** Vector blanks extracted from the page's operator list (optional — text-only
   *  callers may omit). */
  lines?: PdfLine[]
  vlines?: PdfVLine[]
  boxes?: PdfBox[]
}

/** A detected blank, in the SAME normalized coordinate space as
 *  LeaseSignatureField: 0..1, top-left origin. */
export type DetectedBlank = {
  page: number
  x: number
  y: number
  w: number
  h: number
  /** Text immediately left of the run on the same line — the blank's caption
   *  in the document ("เบอร์โทร", "อายุ", …). Empty when nothing usable. */
  label: string
  /** Set when the label confidently maps to a LEASE_AUTOFILL_VARS entry. */
  variable?: string
  /** 'signature' when the caption is a signing line (ลงชื่อ…). */
  kind?: 'signature'
  /** Where the blank came from: printed dots/underscores, a drawn line, or a
   *  drawn rectangle. Informational — lets the UI or tests distinguish. */
  source?: 'text' | 'line' | 'box'
  /** For signature blanks: the party printed after the blank
   *  ("ลงชื่อ……ผู้ให้เช่า" → owner). Defaults to tenant when unstated. */
  role?: 'tenant' | 'owner'
}

// Glyphs a document uses to draw a blank: ASCII dot, one-dot/two-dot leaders,
// horizontal ellipsis, underscore. (Thai docs overwhelmingly use dots.)
const BLANK_RUN = /[.․‥…_]{3,}/g

// Existing-field shape needed for dedupe (subset of LeaseSignatureField).
type ExistingBox = { page: number; x: number; y: number; w: number; h: number }

/** Conservative label → autofill-variable mapping. Order matters (ผู้ให้เช่า
 *  must win before the ผู้เช่า substring). Anything not clearly mappable stays
 *  an input field with the label as its caption — a wrong guess costs the
 *  owner more trust than no guess. */
export function mapLabelToVariable(label: string): string | undefined {
  const l = label.trim()
  if (!l) return undefined
  // Ranked by POSITION: the keyword whose match ends closest to the blank wins.
  // "…เรียกว่าผู้ให้เช่า ฝ่ายหนึ่งกับผู้เช่า" ends in ผู้เช่า — that blank is the
  // TENANT's name even though ผู้ให้เช่า also appears earlier in the caption.
  const RULES: Array<[string, string]> = [
    ['ผู้ให้เช่า', 'ชื่อผู้ให้เช่า'],
    ['ผู้เช่า', 'ชื่อผู้เช่า'],
    ['ห้องเลขที่', 'ห้อง'],
    ['ห้อง', 'ห้อง'],
    ['เบอร์โทร', 'เบอร์โทรผู้เช่า'],
    ['โทรศัพท์', 'เบอร์โทรผู้เช่า'],
    ['บัตรประชาชน', 'เลขบัตรประชาชนผู้เช่า'],
  ]
  let best: { end: number; len: number; variable: string } | null = null
  for (const [kw, variable] of RULES) {
    const at = l.lastIndexOf(kw)
    if (at < 0) continue
    const end = at + kw.length
    if (!best || end > best.end || (end === best.end && kw.length > best.len)) {
      best = { end, len: kw.length, variable }
    }
  }
  return best?.variable
}

/** Caption of a blank = the text between the PREVIOUS dotted run and this one
 *  ("เดือน......พ.ศ......" → the second blank's caption is "พ.ศ", not the whole
 *  line). Split on dot runs, keep the last non-empty segment, cap the length
 *  (Thai has no word spaces, so a fixed tail is the best hint available). */
function cleanLabel(raw: string): string {
  let last = ''
  for (const seg of raw.split(/[.․‥…_]{2,}/)) {
    // Whitespace inside a Thai caption is an artifact of the PDF splitting
    // text into tiny runs ("เบอร์ โทร") — Thai has no intra-word spaces, so
    // dropping them restores the real word and lets keyword mapping fire.
    const t = seg.replace(/\s+/g, '')
    if (t) last = t
  }
  if (!last) return ''
  return last.length > 18 ? last.slice(-18) : last
}

/**
 * Extract drawn blanks — horizontal lines and empty rectangles — from a pdf.js
 * operator list. Exists because many documents draw their blanks instead of
 * printing dots: Word underlines are thin filled rects, tables give write-in
 * boxes, and none of them appear in the text layer at all.
 *
 * `opList` is page.getOperatorList()'s result ({fnArray, argsArray}); `OPS` is
 * pdf.js's opcode enum, passed in so this module stays dependency-free. Modern
 * pdf.js bundles each path as constructPath(paintOp, paths, minMax) with a
 * precomputed LOCAL-space bounding box — so classification only needs that box
 * pushed through the tracked CTM, never the raw path stream. Unknown shapes are
 * skipped silently: detection is best-effort by design.
 */
export function extractGraphicsFromOpList(
  opList: { fnArray: number[]; argsArray: unknown[] },
  OPS: Record<string, number>,
  pageWidth: number,
  pageHeight: number,
): { lines: PdfLine[]; vlines: PdfVLine[]; boxes: PdfBox[] } {
  const lines: PdfLine[] = []
  const vlines: PdfVLine[] = []
  const boxes: PdfBox[] = []

  const STROKES = new Set(
    [OPS.stroke, OPS.closeStroke, OPS.fillStroke, OPS.eoFillStroke, OPS.closeFillStroke].filter(
      (n) => typeof n === 'number',
    ),
  )
  const FILLS = new Set([OPS.fill, OPS.eoFill].filter((n) => typeof n === 'number'))

  // Minimal CTM tracking: save/restore/transform are the only ops that move
  // geometry between constructPath calls in practice.
  type M = [number, number, number, number, number, number]
  let ctm: M = [1, 0, 0, 1, 0, 0]
  const stack: M[] = []
  const mul = (m1: M, m2: M): M => [
    m1[0] * m2[0] + m1[2] * m2[1],
    m1[1] * m2[0] + m1[3] * m2[1],
    m1[0] * m2[2] + m1[2] * m2[3],
    m1[1] * m2[2] + m1[3] * m2[3],
    m1[0] * m2[4] + m1[2] * m2[5] + m1[4],
    m1[1] * m2[4] + m1[3] * m2[5] + m1[5],
  ]
  const apply = (x: number, y: number): [number, number] => [
    ctm[0] * x + ctm[2] * y + ctm[4],
    ctm[1] * x + ctm[3] * y + ctm[5],
  ]

  for (let i = 0; i < opList.fnArray.length; i++) {
    const fn = opList.fnArray[i]
    if (fn === OPS.save) {
      stack.push(ctm)
      continue
    }
    if (fn === OPS.restore) {
      ctm = stack.pop() ?? [1, 0, 0, 1, 0, 0]
      continue
    }
    if (fn === OPS.transform) {
      const a = opList.argsArray[i] as number[]
      if (Array.isArray(a) && a.length === 6) ctm = mul(ctm, a as M)
      continue
    }
    if (fn !== OPS.constructPath) continue
    // Rotated/skewed CTM → geometry isn't axis-aligned; skip rather than guess.
    if (Math.abs(ctm[1]) > 1e-3 || Math.abs(ctm[2]) > 1e-3) continue

    const args = opList.argsArray[i] as unknown[]
    if (!Array.isArray(args) || args.length < 3 || typeof args[0] !== 'number') continue
    const paintOp = args[0] as number
    const minMax = args[2] as ArrayLike<number> | undefined
    if (!minMax || minMax.length !== 4) continue

    const [ax, ay] = apply(minMax[0], minMax[1])
    const [bx, by] = apply(minMax[2], minMax[3])
    const x0 = Math.min(ax, bx)
    const x1 = Math.max(ax, bx)
    const y0 = Math.min(ay, by)
    const y1 = Math.max(ay, by)
    const w = x1 - x0
    const h = y1 - y0

    const isPaintStroke = STROKES.has(paintOp)
    const isPaintFill = FILLS.has(paintOp)
    if (!isPaintStroke && !isPaintFill) continue

    // Thin + wide → a drawn line (stroked rule, or a Word underline drawn as a
    // hairline FILLED rect). Length gates: long enough to write on, but not a
    // full-width section divider.
    if (h <= 2.5 && w >= pageWidth * 0.04 && w <= pageWidth * 0.92) {
      lines.push({ x1: x0, x2: x1, y: (y0 + y1) / 2 })
      continue
    }
    // Thin + tall → a vertical rule. Alone it means nothing; combined with the
    // horizontals it is a table's column border (Word draws each column line as
    // ONE full-height segment), which is what lets empty cells become fields.
    if (w <= 2.5 && h >= pageHeight * 0.01) {
      vlines.push({ x: (x0 + x1) / 2, y1: y0, y2: y1 })
      continue
    }
    // Stroked rectangle of writable proportions → a box. Fills excluded: a
    // large filled rect is shading, not something you write inside.
    if (
      isPaintStroke &&
      w >= pageWidth * 0.05 &&
      w <= pageWidth * 0.75 &&
      h >= pageHeight * 0.012 &&
      h <= pageHeight * 0.18
    ) {
      boxes.push({ x: x0, y: y0, w, h })
    }
  }
  return { lines, vlines, boxes }
}

type Candidate = {
  page: number
  // PDF units, baseline coordinates — merged before converting to normalized.
  xStart: number
  xEnd: number
  baseline: number
  fontH: number
  labelLeft: string
  labelRight?: string
  source?: 'text' | 'line'
}

/**
 * detectBlanks finds dotted fill-in runs and returns suggested field boxes.
 *
 * `existing` suppresses suggestions that substantially overlap fields the
 * owner already placed, so re-running the detection never duplicates.
 */
export function detectBlanks(
  pages: PdfPageText[],
  existing: ExistingBox[] = [],
): DetectedBlank[] {
  const out: DetectedBlank[] = []

  for (const pg of pages) {
    if (pg.pageWidth <= 0 || pg.pageHeight <= 0) continue

    // 1. Collect raw dotted-run candidates with their line geometry.
    const cands: Candidate[] = []
    for (const it of pg.items) {
      const str = it.str ?? ''
      if (!str) continue
      const [, b, , d, e, f] = it.transform
      const fontH = Math.max(Math.hypot(b, d), 1)
      BLANK_RUN.lastIndex = 0
      let m: RegExpExecArray | null
      while ((m = BLANK_RUN.exec(str))) {
        // Substring position estimated proportionally by character count.
        // Exact when the run is the whole item (the common case for dot
        // leaders); an approximation otherwise — the boxes are draggable, so
        // being a few glyphs off is acceptable, being absent is not.
        const frac0 = m.index / str.length
        const frac1 = (m.index + m[0].length) / str.length
        cands.push({
          page: pg.page,
          xStart: e + it.width * frac0,
          xEnd: e + it.width * frac1,
          baseline: f,
          fontH,
          labelLeft: '',
        })
      }
    }

    // 1b. Drawn lines join as candidates too — AFTER a text-overlap check:
    //     an underline beneath printed text is decoration, not a blank, so a
    //     line with text sitting directly on it is dropped. fontH for a drawn
    //     line comes from the page's median text size (there are no glyphs on
    //     the line itself to measure).
    const fontSizes = pg.items
      .map((it) => Math.hypot(it.transform[1], it.transform[3]))
      .filter((v) => v > 4)
      .sort((a, b2) => a - b2)
    const medianFontH = fontSizes.length ? fontSizes[Math.floor(fontSizes.length / 2)] : 13

    // Ruled-paper filter: a stack of lines sharing the SAME horizontal span is
    // ruling for handwriting (or a table grid), not a set of blanks — the real
    // contract's attachment pages carry 20+ of them. Four identical spans on
    // one page is already overwhelming evidence; genuine drawn blanks vary in
    // width and sit next to captions.
    const spanKey = (l: PdfLine) => `${Math.round(l.x1 / 4)}|${Math.round(l.x2 / 4)}`
    const spanCounts = new Map<string, number>()
    for (const l of pg.lines ?? []) {
      spanCounts.set(spanKey(l), (spanCounts.get(spanKey(l)) ?? 0) + 1)
    }

    for (const ln of pg.lines ?? []) {
      if ((spanCounts.get(spanKey(ln)) ?? 0) >= 4) continue
      const lineW = ln.x2 - ln.x1
      // Text ON the line (baseline within one line-height above it, overlapping
      // ≥40% of its width) → underlined text, not a blank.
      let covered = 0
      for (const it of pg.items) {
        const [, , , , e, f] = it.transform
        if (f < ln.y - 2 || f > ln.y + medianFontH * 1.1) continue
        const right = e + it.width
        const ox = Math.min(right, ln.x2) - Math.max(e, ln.x1)
        if (ox > 0 && it.str.trim() && !/^[.․‥…_\s]+$/.test(it.str)) covered += ox
      }
      if (covered > lineW * 0.4) continue
      // Skip when a printed dot-run already claimed this spot (a dotted blank
      // that ALSO has a rule under it must not double-detect).
      const dup = cands.some(
        (c) =>
          Math.abs(c.baseline - ln.y) < medianFontH * 0.8 &&
          Math.min(c.xEnd, ln.x2) - Math.max(c.xStart, ln.x1) > lineW * 0.3,
      )
      if (dup) continue
      cands.push({
        page: pg.page,
        xStart: ln.x1,
        xEnd: ln.x2,
        // Writing sits ON the rule, so treat the rule as the baseline.
        baseline: ln.y + medianFontH * 0.15,
        fontH: medianFontH,
        labelLeft: '',
        source: 'line',
      })
    }

    // 2. Merge runs that continue on the same line: dot leaders are often
    //    emitted as several adjacent items. Same baseline (within half a line)
    //    and a small horizontal gap → one blank.
    cands.sort((a, b2) => b2.baseline - a.baseline || a.xStart - b2.xStart)
    const merged: Candidate[] = []
    for (const c of cands) {
      const prev = merged[merged.length - 1]
      if (
        prev &&
        Math.abs(prev.baseline - c.baseline) < Math.max(prev.fontH, c.fontH) * 0.5 &&
        c.xStart - prev.xEnd < Math.max(prev.fontH, c.fontH) * 1.5 &&
        c.xStart >= prev.xStart
      ) {
        prev.xEnd = Math.max(prev.xEnd, c.xEnd)
        prev.fontH = Math.max(prev.fontH, c.fontH)
        if (!prev.labelLeft) prev.labelLeft = c.labelLeft
        continue
      }
      merged.push({ ...c })
    }

    // 3. Label = the reconstructed LINE text left of the run. PDFs from word
    //    processors split a sentence into many small runs (this one emits
    //    near-single glyphs), so the nearest single item is a fragment like
    //    "อง" — the caption only exists once the whole line is stitched back
    //    together in x-order. Items straddling the run start contribute a
    //    proportional prefix.
    for (const c of merged) {
      const parts: Array<{ x: number; s: string }> = []
      for (const it of pg.items) {
        const [, b, , d, e, f] = it.transform
        const fh = Math.max(Math.hypot(b, d), 1)
        if (Math.abs(f - c.baseline) > Math.max(fh, c.fontH) * 0.6) continue
        const right = e + it.width
        if (right <= c.xStart + c.fontH * 0.3) {
          parts.push({ x: e, s: it.str })
        } else if (e < c.xStart && it.width > 0) {
          const n = Math.floor((it.str.length * (c.xStart - e)) / it.width)
          if (n > 0) parts.push({ x: e, s: it.str.slice(0, n) })
        }
      }
      parts.sort((a, b2) => a.x - b2.x)
      c.labelLeft = cleanLabel(parts.map((p2) => p2.s).join(''))

      // Right-side text names the signer on signature lines
      // ("ลงชื่อ……ผู้ให้เช่า") — collected here, consumed in step 4.
      const rparts: Array<{ x: number; s: string }> = []
      for (const it of pg.items) {
        const [, b, , d, e, f] = it.transform
        const fh = Math.max(Math.hypot(b, d), 1)
        if (Math.abs(f - c.baseline) > Math.max(fh, c.fontH) * 0.6) continue
        if (e >= c.xEnd - c.fontH * 0.3) rparts.push({ x: e, s: it.str })
      }
      rparts.sort((a, b2) => a.x - b2.x)
      // Stop at the NEXT blank and keep the caption short: on a two-column
      // signature line ("ลงชื่อ…ผู้เช่า  ลงชื่อ…ผู้ให้เช่า") reading too far right
      // would attribute the SECOND column's party to the first box.
      let right = ''
      for (const p2 of rparts) {
        if (BLANK_RUN.test(p2.s)) {
          BLANK_RUN.lastIndex = 0
          break
        }
        BLANK_RUN.lastIndex = 0
        right += p2.s.replace(/[.․‥…_\s]+/g, '')
        if (right.length >= 12) break
      }
      c.labelRight = right.slice(0, 12)
    }

    // 4. Convert to normalized top-left boxes.
    for (const c of merged) {
      const runW = c.xEnd - c.xStart
      // Skip micro-runs (ellipsis in prose, "ฯลฯ..." etc.) — a real blank is
      // wide enough to write in.
      if (runW < c.fontH * 1.6) continue

      const padX = c.fontH * 0.4
      // The box straddles the dotted line: bottom just under the baseline,
      // most of the height above it — that's where stamped text lands.
      const topPdf = c.baseline + c.fontH * 1.35
      const bottomPdf = c.baseline - c.fontH * 0.45

      const x = Math.max(0, (c.xStart - padX) / pg.pageWidth)
      const w = Math.min(1 - x, (runW + padX * 2) / pg.pageWidth)
      const y = Math.max(0, 1 - topPdf / pg.pageHeight)
      const h = Math.min(1 - y, (topPdf - bottomPdf) / pg.pageHeight)
      if (w <= 0 || h <= 0) continue

      // 5. Dedupe against owner-placed fields: candidate centre inside an
      //    existing box, or heavy overlap, → the owner already handled it.
      const cx = x + w / 2
      const cy = y + h / 2
      const clash = existing.some((ex) => {
        if (ex.page !== c.page) return false
        const inX = cx >= ex.x && cx <= ex.x + ex.w
        const inY = cy >= ex.y && cy <= ex.y + ex.h
        if (inX && inY) return true
        const ox = Math.max(0, Math.min(x + w, ex.x + ex.w) - Math.max(x, ex.x))
        const oy = Math.max(0, Math.min(y + h, ex.y + ex.h) - Math.max(y, ex.y))
        return (ox * oy) / (w * h) > 0.4
      })
      if (clash) continue

      const label = c.labelLeft
      const isSignature = label.includes('ลงชื่อ')
      if (isSignature) {
        // A signature needs drawing room: stretch the box upward (~one extra
        // line) while keeping its bottom on the printed line.
        const extra = (c.fontH * 1.2) / pg.pageHeight
        const yTop = Math.max(0, y - extra)
        out.push({
          page: c.page,
          x,
          y: yTop,
          w,
          h: Math.min(1 - yTop, h + (y - yTop)),
          label,
          kind: 'signature',
          role: (c.labelRight ?? '').includes('ผู้ให้เช่า') ? 'owner' : 'tenant',
          source: c.source ?? 'text',
        })
        continue
      }
      out.push({
        page: c.page,
        x,
        y,
        w,
        h,
        label,
        variable: mapLabelToVariable(label),
        source: c.source ?? 'text',
      })
    }
    // 6. Drawn rectangles → write-in boxes. Geometry comes straight from the
    //    rect; the caption is read like a line's (text left of the box at its
    //    vertical middle). A box with text INSIDE is a filled table cell or a
    //    label frame — skipped.
    for (const bx of pg.boxes ?? []) {
      const inside = pg.items.some((it) => {
        const [, , , , e, f] = it.transform
        if (!it.str.trim()) return false
        const right = e + it.width
        return (
          f > bx.y + 1 &&
          f < bx.y + bx.h - 1 &&
          Math.min(right, bx.x + bx.w) - Math.max(e, bx.x) > Math.min(bx.w, it.width) * 0.3
        )
      })
      if (inside) continue

      const probe: Candidate = {
        page: pg.page,
        xStart: bx.x,
        xEnd: bx.x + bx.w,
        baseline: bx.y + bx.h / 2 - medianFontH * 0.35,
        fontH: medianFontH,
        labelLeft: '',
      }
      {
        const parts: Array<{ x: number; s: string }> = []
        for (const it of pg.items) {
          const [, b, , d, e, f] = it.transform
          const fh = Math.max(Math.hypot(b, d), 1)
          if (Math.abs(f - probe.baseline) > Math.max(fh, probe.fontH) * 0.8) continue
          const right = e + it.width
          if (right <= probe.xStart + probe.fontH * 0.3) parts.push({ x: e, s: it.str })
        }
        parts.sort((a, b2) => a.x - b2.x)
        probe.labelLeft = cleanLabel(parts.map((p2) => p2.s).join(''))
      }

      const x = Math.max(0, bx.x / pg.pageWidth)
      const w = Math.min(1 - x, bx.w / pg.pageWidth)
      const yTop = Math.max(0, 1 - (bx.y + bx.h) / pg.pageHeight)
      const h = Math.min(1 - yTop, bx.h / pg.pageHeight)
      if (w <= 0 || h <= 0) continue

      const cx = x + w / 2
      const cy = yTop + h / 2
      const clash = existing.some((ex) => {
        if (ex.page !== pg.page) return false
        const inX = cx >= ex.x && cx <= ex.x + ex.w
        const inY = cy >= ex.y && cy <= ex.y + ex.h
        if (inX && inY) return true
        const ox = Math.max(0, Math.min(x + w, ex.x + ex.w) - Math.max(x, ex.x))
        const oy = Math.max(0, Math.min(yTop + h, ex.y + ex.h) - Math.max(yTop, ex.y))
        return (ox * oy) / (w * h) > 0.4
      })
      if (clash) continue

      const label = probe.labelLeft
      if (label.includes('ลงชื่อ')) {
        out.push({
          page: pg.page, x, y: yTop, w, h, label,
          kind: 'signature', source: 'box',
          role: 'tenant',
        })
      } else {
        out.push({
          page: pg.page, x, y: yTop, w, h, label,
          variable: mapLabelToVariable(label), source: 'box',
        })
      }
    }

    // 7. TABLE CELLS. Word draws a table as a grid of edge segments — one
    //    full-height vertical per column border, one horizontal per row border
    //    — never as rectangles, so the standalone-box branch can't see it.
    //    Reconstruct the grid and emit a field for every EMPTY cell: that is
    //    precisely the write-in column of a checklist. (The same row borders
    //    are refused by the ruled-paper filter above, and rightly so — a
    //    border is not a blank; the CELL between borders is.)
    const vls = pg.vlines ?? []
    const rawH = pg.lines ?? []
    if (vls.length >= 2 && rawH.length >= 3) {
      // Cluster verticals by x and horizontals by y (segments drawn per-cell
      // merge back into one border line).
      const xs: Array<{ x: number; y1: number; y2: number }> = []
      for (const v of [...vls].sort((a, b2) => a.x - b2.x)) {
        const last = xs[xs.length - 1]
        if (last && v.x - last.x <= 2.5) {
          last.y1 = Math.min(last.y1, v.y1)
          last.y2 = Math.max(last.y2, v.y2)
        } else xs.push({ ...v })
      }
      const ys: Array<{ y: number; x1: number; x2: number }> = []
      for (const hl of [...rawH].sort((a, b2) => a.y - b2.y)) {
        const last = ys[ys.length - 1]
        if (last && hl.y - last.y <= 2.5) {
          last.x1 = Math.min(last.x1, hl.x1)
          last.x2 = Math.max(last.x2, hl.x2)
        } else ys.push({ ...hl })
      }
      ys.sort((a, b2) => b2.y - a.y) // top → bottom (PDF y grows upward)

      let cellCount = 0
      for (let ci = 0; ci + 1 < xs.length && cellCount < 60; ci++) {
        const xL = xs[ci]
        const xR = xs[ci + 1]
        for (let ri = 0; ri + 1 < ys.length && cellCount < 60; ri++) {
          const yT = ys[ri]
          const yB = ys[ri + 1]
          // The four borders must genuinely enclose the cell.
          const spansX = (hl: { x1: number; x2: number }) =>
            hl.x1 <= xL.x + 4 && hl.x2 >= xR.x - 4
          const spansY = (v: { y1: number; y2: number }) =>
            v.y1 <= yB.y + 4 && v.y2 >= yT.y - 4
          if (!spansX(yT) || !spansX(yB) || !spansY(xL) || !spansY(xR)) continue

          const w = xR.x - xL.x
          const h = yT.y - yB.y
          if (w < pg.pageWidth * 0.03 || w > pg.pageWidth * 0.7) continue
          if (h < pg.pageHeight * 0.012 || h > pg.pageHeight * 0.15) continue

          // Only EMPTY cells become fields — a cell with content is data.
          const hasText = pg.items.some((it) => {
            if (!it.str.trim()) return false
            const [, , , , e, f] = it.transform
            if (f <= yB.y + 1 || f >= yT.y - 1) return false
            const right = e + it.width
            return Math.min(right, xR.x - 2) - Math.max(e, xL.x + 2) > 1
          })
          if (hasText) continue

          // Caption = the FIRST column's text on the same row ("เตียง ที่นอน"
          // names the whole checklist row).
          let label = ''
          if (ci > 0) {
            const parts: Array<{ x: number; s: string }> = []
            for (const it of pg.items) {
              const [, , , , e, f] = it.transform
              if (f <= yB.y + 1 || f >= yT.y - 1) continue
              if (e >= xs[0].x - 2 && e + it.width <= xs[1].x + 6) parts.push({ x: e, s: it.str })
            }
            parts.sort((a, b2) => a.x - b2.x)
            label = cleanLabel(parts.map((p2) => p2.s).join(''))
          }

          const nx = Math.max(0, xL.x / pg.pageWidth)
          const nw = Math.min(1 - nx, w / pg.pageWidth)
          const ny = Math.max(0, 1 - yT.y / pg.pageHeight)
          const nh = Math.min(1 - ny, h / pg.pageHeight)
          const cx = nx + nw / 2
          const cy = ny + nh / 2
          const clash = existing.some((ex) => {
            if (ex.page !== pg.page) return false
            return cx >= ex.x && cx <= ex.x + ex.w && cy >= ex.y && cy <= ex.y + ex.h
          })
          if (clash) continue

          out.push({
            page: pg.page,
            x: nx, y: ny, w: nw, h: nh,
            label,
            variable: undefined,
            source: 'box',
          })
          cellCount++
        }
      }
    }
  }

  // Breathing room: text-measure positions are approximate (proportional
  // width estimates over Thai glyphs), so a blank's left edge often lands ON
  // the tail of its label ("ห้อง[TEST"). Inset text/line blanks slightly to
  // the right; table cells stay put — they align to real drawn borders.
  const GAP_X = 0.008
  for (const b of out) {
    if (b.source === 'box') continue
    b.x = Math.min(b.x + GAP_X, 0.98)
    b.w = Math.max(b.w - GAP_X, 0.02)
  }

  return out
}
