// Entry point for the bundled pdf.js worker.
//
// The worker script needs the same runtime polyfills as the main thread (it
// has its own "for await (const chunk of readable)" and Promise.withResolvers
// sites). ES module imports are hoisted and evaluated in order, so putting the
// compat module FIRST is the only ordering guarantee available here — do not
// convert this to a call inside function bodies.
import './pdfjsCompat'
import 'pdfjs-dist/build/pdf.worker.min.mjs'
