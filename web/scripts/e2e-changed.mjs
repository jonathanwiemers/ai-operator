// The changed browser checks (docs/contributing/web-ui.md "Checks"): runs only
// the tests of web/e2e/*.spec.ts whose lines changed since a base ref, at
// every width. A changed line belongs to the closest test or describe declared
// at or above it; that test (all widths of a width loop share its line) or the
// whole describe runs. A changed line above a file's first test (imports,
// helpers, fixtures setup) runs the whole file. Changes outside the spec
// files (fixtures, known-a11y.ts) select nothing here: the journey set and
// the nightly full set cover them.
//
//   node scripts/e2e-changed.mjs [base]   (npm run e2e:changed; base defaults
//   to $E2E_BASE, then the merge request's $CI_MERGE_REQUEST_DIFF_BASE_SHA,
//   then origin/main; a base missing from a shallow clone is fetched)
import { execFileSync, spawnSync } from 'node:child_process'

const base =
  process.argv[2] || process.env.E2E_BASE || process.env.CI_MERGE_REQUEST_DIFF_BASE_SHA || 'origin/main'
const git = (...args) => execFileSync('git', args, { encoding: 'utf8', maxBuffer: 64 << 20 })

try {
  git('cat-file', '-e', `${base}^{commit}`)
} catch {
  git('fetch', '--quiet', '--depth=1', 'origin', base)
}

// Changed line numbers (new side) per spec file, relative to web/.
const changed = new Map()
const diff = git('diff', '-U0', '--relative', base, '--', 'e2e/*.spec.ts')
let file = null
for (const line of diff.split('\n')) {
  if (line.startsWith('+++ ')) {
    file = line === '+++ /dev/null' ? null : line.slice(6)
    if (file && !changed.has(file)) changed.set(file, [])
    continue
  }
  const hunk = file && /^@@ -\S+ \+(\d+)(?:,(\d+))? @@/.exec(line)
  if (!hunk) continue
  const start = Number(hunk[1])
  const count = hunk[2] === undefined ? 1 : Number(hunk[2])
  // A pure deletion (count 0) sits after line `start`: it touches that line.
  for (let n = start; n < start + Math.max(count, 1); n++) changed.get(file).push(n)
}

if (changed.size === 0) {
  console.log(`No browser check changed since ${base}.`)
  process.exit(0)
}

const list = JSON.parse(
  execFileSync('npx', ['playwright', 'test', '--list', '--reporter=json', ...[...changed.keys()]], {
    encoding: 'utf8',
    maxBuffer: 64 << 20,
  }),
)

// Declarations (tests and describes) per file, by line.
const decls = new Map()
function walk(suite, file) {
  for (const s of suite.suites ?? []) {
    if (s.line > 0) decls.get(file).push(s.line)
    walk(s, file)
  }
  for (const spec of suite.specs ?? []) decls.get(file).push(spec.line)
}
for (const top of list.suites) {
  const f = `e2e/${top.file}`
  decls.set(f, [])
  walk(top, f)
}

const targets = new Set()
for (const [f, lines] of changed) {
  const at = [...new Set(decls.get(f) ?? [])].sort((a, b) => a - b)
  if (at.length === 0) continue
  for (const n of lines) {
    const owner = at.filter((l) => l <= n).pop()
    if (owner === undefined) {
      targets.add(f)
      break
    }
    targets.add(`${f}:${owner}`)
  }
}
// A whole file wins over its single tests.
const args = [...targets].filter((t) => !t.includes(':') || !targets.has(t.split(':')[0]))

if (args.length === 0) {
  console.log(`Only deleted checks since ${base}.`)
  process.exit(0)
}
console.log(`Changed browser checks since ${base}: ${args.join(' ')}`)
const run = spawnSync('npx', ['playwright', 'test', ...args], { stdio: 'inherit' })
process.exit(run.status ?? 1)
