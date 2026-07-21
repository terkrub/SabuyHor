// Runtime polyfills pdf.js 6.x silently depends on but ships without.
//
// The one that bit us in production: `getTextContent` (and the image
// DecompressionStream paths) do `for await (const v of readableStream)`, but
// Safari — including iPadOS 26 — and Chrome/WebView < 124 never implemented
// async iteration of ReadableStream, so every page throws
// "TypeError: undefined is not a function" before detection even starts.
// pdf.js's own legacy build ships the exact same loop, so switching builds is
// not a fix; installing the missing protocol is.
//
// Runs in BOTH contexts: the main thread (installed by getPdfjs() right before
// the dynamic import) and the worker (pdfWorkerEntry.ts imports this module
// first, so module-evaluation order puts it ahead of the worker script). Both
// paths are feature-detected and idempotent — browsers with the native APIs
// are left untouched.

function installReadableStreamAsyncIterator(): boolean {
  const RS = (globalThis as { ReadableStream?: { prototype: object } }).ReadableStream
  if (!RS) return false
  const proto = RS.prototype as Record<PropertyKey, unknown>
  if (typeof proto[Symbol.asyncIterator] === 'function') return false
  proto[Symbol.asyncIterator] = function (this: ReadableStream) {
    const reader = this.getReader()
    return {
      next() {
        return reader.read()
      },
      // Native semantics (preventCancel = false): an early exit cancels the
      // stream so the producer stops pumping, then releases the lock.
      return(value?: unknown) {
        return reader
          .cancel(value)
          .catch(() => undefined)
          .then(() => {
            try {
              reader.releaseLock()
            } catch {
              /* already released by cancel */
            }
            return { done: true as const, value }
          })
      },
      [Symbol.asyncIterator]() {
        return this
      },
    }
  }
  return true
}

// pdf.js dispatches EVERY worker message through Promise.try (Safari 18.2+ /
// Chrome 128+) — without it, even plain document load fails on older devices.
function installPromiseTry(): boolean {
  const P = Promise as PromiseConstructor & { try?: unknown }
  if (typeof P.try === 'function') return false
  P.try = function (
    this: PromiseConstructor | undefined,
    fn: (...args: unknown[]) => unknown,
    ...args: unknown[]
  ) {
    const C = typeof this === 'function' ? this : Promise
    return new C((resolve) => resolve(fn(...args)))
  }
  return true
}

function installPromiseWithResolvers(): boolean {
  const P = Promise as PromiseConstructor & { withResolvers?: unknown }
  if (typeof P.withResolvers === 'function') return false
  P.withResolvers = function (this: PromiseConstructor | undefined) {
    const C = typeof this === 'function' ? this : Promise
    let resolve!: (value: unknown) => void
    let reject!: (reason?: unknown) => void
    const promise = new C((res, rej) => {
      resolve = res
      reject = rej
    })
    return { promise, resolve, reject }
  }
  return true
}

// The remaining four are 2025-era APIs pdf.js 6.x calls unconditionally on the
// LOAD/RENDER path (adversarial audit, with line evidence): PDFObjects
// get/resolve uses Map.getOrInsertComputed for every font/image object, the
// worker font sanitizer sums glyph sizes with Math.sumPrecise, and URL.parse /
// Set.intersection sit on document-open. Only late-2025 engines (Safari 26,
// Chrome ~140) ship them — without shims, older Android/iPad devices fail at
// render even though OUR code never calls these.

function installMapGetOrInsertComputed(): boolean {
  const proto = Map.prototype as Map<unknown, unknown> & {
    getOrInsertComputed?: unknown
  }
  if (typeof proto.getOrInsertComputed === 'function') return false
  proto.getOrInsertComputed = function (
    this: Map<unknown, unknown>,
    key: unknown,
    compute: (key: unknown) => unknown,
  ) {
    if (!this.has(key)) this.set(key, compute(key))
    return this.get(key)
  }
  return true
}

function installMathSumPrecise(): boolean {
  const M = Math as Math & { sumPrecise?: unknown }
  if (typeof M.sumPrecise === 'function') return false
  // Plain summation, not the spec's exact algorithm — pdf.js only ever sums
  // integer byte sizes, where they are identical.
  M.sumPrecise = function (values: Iterable<number>) {
    let sum = 0
    for (const v of values) sum += v
    return sum
  }
  return true
}

function installUrlParse(): boolean {
  const U = URL as typeof URL & { parse?: unknown }
  if (typeof U.parse === 'function') return false
  U.parse = function (url: string, base?: string) {
    try {
      return new URL(url, base)
    } catch {
      return null
    }
  }
  return true
}

function installSetIntersection(): boolean {
  const proto = Set.prototype as Set<unknown> & { intersection?: unknown }
  if (typeof proto.intersection === 'function') return false
  proto.intersection = function (this: Set<unknown>, other: { has(v: unknown): boolean }) {
    const out = new Set<unknown>()
    for (const v of this) if (other.has(v)) out.add(v)
    return out
  }
  return true
}

/** Idempotent; safe to call any number of times in any context. */
export function installPdfjsCompat(): void {
  const installed: string[] = []
  if (installReadableStreamAsyncIterator()) installed.push('ReadableStream[Symbol.asyncIterator]')
  if (installPromiseWithResolvers()) installed.push('Promise.withResolvers')
  if (installPromiseTry()) installed.push('Promise.try')
  if (installMapGetOrInsertComputed()) installed.push('Map.getOrInsertComputed')
  if (installMathSumPrecise()) installed.push('Math.sumPrecise')
  if (installUrlParse()) installed.push('URL.parse')
  if (installSetIntersection()) installed.push('Set.intersection')
  if (installed.length) {
    // Deliberate: shows up in a remote-inspector session on the exact devices
    // where these gaps exist, confirming the polyfill (not luck) is in play.
    console.info('[pdfjs-compat] polyfilled:', installed.join(', '))
  }
}

// Module-evaluation side effect: this is what guarantees ordering inside the
// bundled worker, where an explicit call site would run AFTER hoisted imports.
installPdfjsCompat()
