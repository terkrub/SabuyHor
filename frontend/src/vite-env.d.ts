/// <reference types="vite/client" />

declare module '*.md?raw' {
  const content: string
  export default content
}

// Side-effect import used by pdfWorkerEntry.ts; the package ships no types
// for its worker bundle.
declare module 'pdfjs-dist/build/pdf.worker.min.mjs'
