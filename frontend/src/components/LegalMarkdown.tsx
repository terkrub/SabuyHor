import type { ComponentPropsWithoutRef, ReactNode } from 'react'
import ReactMarkdown from 'react-markdown'
import { Link } from 'react-router-dom'
import remarkGfm from 'remark-gfm'

// Tailwind-styled element map for rendering the legal markdown (no typography
// plugin needed). Shared by the standalone /terms,/privacy,/dpa pages and the
// in-register modal so the documents look identical everywhere.
const mdComponents = {
  h1: (p: ComponentPropsWithoutRef<'h1'>) => (
    <h1 className="mb-4 mt-0 text-2xl font-bold text-slate-800" {...p} />
  ),
  h2: (p: ComponentPropsWithoutRef<'h2'>) => (
    <h2 className="mb-3 mt-8 border-b border-slate-200 pb-1.5 text-xl font-semibold text-slate-800" {...p} />
  ),
  h3: (p: ComponentPropsWithoutRef<'h3'>) => (
    <h3 className="mb-2 mt-5 text-base font-semibold text-slate-700" {...p} />
  ),
  p: (p: ComponentPropsWithoutRef<'p'>) => (
    <p className="my-3 leading-7 text-slate-700" {...p} />
  ),
  ul: (p: ComponentPropsWithoutRef<'ul'>) => (
    <ul className="my-3 list-disc space-y-1.5 pl-6 text-slate-700" {...p} />
  ),
  ol: (p: ComponentPropsWithoutRef<'ol'>) => (
    <ol className="my-3 list-decimal space-y-1.5 pl-6 text-slate-700" {...p} />
  ),
  li: (p: ComponentPropsWithoutRef<'li'>) => <li className="leading-7" {...p} />,
  blockquote: (p: ComponentPropsWithoutRef<'blockquote'>) => (
    <blockquote
      className="my-4 rounded-lg border-l-4 border-[#1e5a8a]/40 bg-slate-50 px-4 py-3 text-slate-700 [&>p]:my-1.5"
      {...p}
    />
  ),
  strong: (p: ComponentPropsWithoutRef<'strong'>) => (
    <strong className="font-semibold text-slate-900" {...p} />
  ),
  hr: () => <hr className="my-7 border-slate-200" />,
  a: ({ href = '', children }: { href?: string; children?: ReactNode }) =>
    href.startsWith('/') ? (
      <Link to={href} className="font-medium text-[#1e5a8a] underline">
        {children}
      </Link>
    ) : (
      <a href={href} target="_blank" rel="noreferrer" className="font-medium text-[#1e5a8a] underline">
        {children}
      </a>
    ),
  table: (p: ComponentPropsWithoutRef<'table'>) => (
    <div className="my-4 overflow-x-auto">
      <table className="w-full border-collapse text-sm" {...p} />
    </div>
  ),
  th: (p: ComponentPropsWithoutRef<'th'>) => (
    <th className="border border-slate-200 bg-slate-50 px-3 py-2 text-left font-medium text-slate-700" {...p} />
  ),
  td: (p: ComponentPropsWithoutRef<'td'>) => (
    <td className="border border-slate-200 px-3 py-2 align-top text-slate-700" {...p} />
  ),
}

export function LegalMarkdown({ markdown }: { markdown: string }) {
  return (
    <div className="text-[15px]">
      <ReactMarkdown remarkPlugins={[remarkGfm]} components={mdComponents}>
        {markdown}
      </ReactMarkdown>
    </div>
  )
}
