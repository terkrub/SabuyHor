import { Link } from 'react-router-dom'
import { LegalMarkdown } from '../components/LegalMarkdown'
import dpaMd from '../content/legal/dpa-tenant-notice-th.md?raw'
import privacyMd from '../content/legal/privacy-th.md?raw'
import termsMd from '../content/legal/terms-th.md?raw'
import sabaiHorLogo from '../img/SabaiHorLogo.png'

function LegalShell({ markdown }: { markdown: string }) {
  return (
    <div className="min-h-screen bg-[var(--sbh-surface)]">
      <header className="sticky top-0 z-10 border-b border-slate-900/5 bg-white/85 backdrop-blur">
        <div className="mx-auto flex max-w-3xl items-center justify-between px-4 py-3 sm:px-6">
          <Link to="/" className="flex items-center gap-2">
            <img src={sabaiHorLogo} alt="สบายหอ" className="h-8 w-auto object-contain" />
          </Link>
          <Link to="/register" className="text-sm text-slate-500 hover:text-slate-700">
            กลับไปสมัครสมาชิก
          </Link>
        </div>
      </header>
      <main className="mx-auto max-w-3xl px-4 py-8 sm:px-6">
        <article className="rounded-2xl border border-slate-200 bg-white p-6 sm:p-8">
          <LegalMarkdown markdown={markdown} />
        </article>
      </main>
    </div>
  )
}

export function TermsPage() {
  return <LegalShell markdown={termsMd} />
}

export function PrivacyPage() {
  return <LegalShell markdown={privacyMd} />
}

export function DpaPage() {
  return <LegalShell markdown={dpaMd} />
}
