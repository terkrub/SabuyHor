import { spawnSync } from 'node:child_process'
import { existsSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = dirname(fileURLToPath(import.meta.url))
const frontendRoot = join(__dirname, '..')
const viteCli = join(frontendRoot, 'node_modules', 'vite', 'bin', 'vite.js')

const node22Candidates = [
  '/opt/homebrew/opt/node@22/bin/node',
  '/usr/local/opt/node@22/bin/node',
]

function nodeVersionOk(major, minor) {
  if (major === 21) return false
  if (major === 20) return minor >= 19
  if (major === 22) return minor >= 12
  return major >= 24
}

const [maj, min] = process.version
  .slice(1)
  .split('.')
  .map((n) => parseInt(n, 10))

let nodeBin = process.execPath

if (!nodeVersionOk(maj, min)) {
  const brewNode = node22Candidates.find((p) => existsSync(p))
  if (brewNode) {
    nodeBin = brewNode
  } else {
    console.error(
      [
        'This project uses Vite 8, which needs Node 20.19+, 22.12+, or 24+.',
        `You are on ${process.version} (Node 21 is not supported).`,
        '',
        'Fix (pick one):',
        '  • brew install node@22 && brew link node@22 --force --overwrite',
        '  • nvm install 22 && nvm use 22   (see frontend/.nvmrc)',
        '',
      ].join('\n'),
    )
    process.exit(1)
  }
}

const args = process.argv.slice(2)
const result = spawnSync(nodeBin, [viteCli, ...args], {
  stdio: 'inherit',
  cwd: frontendRoot,
  env: process.env,
})

process.exit(result.status ?? 1)
