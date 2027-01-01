// The browser baked into Dockerfile.agent-web must match the Playwright the
// web UI pins, and the image's last build step must start it: npm test.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

// pinnedVersion returns the value of the Dockerfile's ARG PLAYWRIGHT_VERSION=
// line, or undefined when there is none.
function pinnedVersion(dockerfile) {
  const m = /^ARG PLAYWRIGHT_VERSION=(\S+)\s*$/m.exec(dockerfile)
  return m ? m[1] : undefined
}

function checkPin(dockerVersion, packageVersion) {
  assert.equal(
    dockerVersion,
    packageVersion,
    `Dockerfile.agent-web pins PLAYWRIGHT_VERSION=${dockerVersion} but web/package.json has @playwright/test ${packageVersion}; bump both`,
  )
}

// instructions returns the Dockerfile's instructions in order, as { name, args }:
// continued lines are joined, comments and blank lines dropped.
function instructions(dockerfile) {
  return dockerfile
    .split('\n')
    .filter((line) => line.trim() !== '' && !line.trimStart().startsWith('#'))
    .join('\n')
    .replace(/\\\s*\n/g, ' ')
    .split('\n')
    .map((line) => /^\s*(\S+)\s*(.*)$/.exec(line))
    .filter(Boolean)
    .map(([, name, args]) => ({ name: name.toUpperCase(), args: args.trim() }))
}

// browserStepProblems says what is wrong with the build step that starts the
// browser; an empty list means the build fails when Chromium does not start.
function browserStepProblems(dockerfile) {
  const all = instructions(dockerfile)
  const step = all.at(-1)
  if (step?.name !== 'RUN') return ['the last instruction is not a RUN that starts the browser']
  const problems = []
  const user = all.findLast((i) => i.name === 'USER')?.args
  if (user !== '1000') problems.push(`the last step runs as USER ${user}, not 1000`)
  if (!/playwright@\$\{PLAYWRIGHT_VERSION\}"? screenshot .*--browser=chromium\b/.test(step.args)) {
    problems.push('the last step does not start Chromium with playwright@${PLAYWRIGHT_VERSION}')
  }
  if (/playwright\S*\s+install\b/.test(step.args)) problems.push('the last step installs a browser')
  if (!/^set -eu?;/.test(step.args) || /\|\||set \+e|;\s*(true|:|exit 0)\s*(;|$)/.test(step.args)) {
    problems.push('the last step swallows a failure')
  }
  return problems
}

test('pinnedVersion finds the ARG line', () => {
  assert.equal(pinnedVersion('FROM x\nARG PLAYWRIGHT_VERSION=1.2.3\nRUN y\n'), '1.2.3')
})

test('pinnedVersion is undefined without the ARG line', () => {
  assert.equal(pinnedVersion('FROM x\nARG OTHER=1\n'), undefined)
  assert.equal(pinnedVersion('# ARG PLAYWRIGHT_VERSION=1.0.0\n'), undefined)
})

test('checkPin names both versions when they differ', () => {
  assert.throws(() => checkPin('1.64.0', '1.65.0'), (err) => {
    assert.match(err.message, /PLAYWRIGHT_VERSION=1\.64\.0/)
    assert.match(err.message, /@playwright\/test 1\.65\.0/)
    return true
  })
  checkPin('1.65.0', '1.65.0')
})

test('Dockerfile.agent-web pins the Playwright of web/package.json', () => {
  const dockerfile = readFileSync(new URL('../../Dockerfile.agent-web', import.meta.url), 'utf8')
  const pkg = JSON.parse(readFileSync(new URL('../package.json', import.meta.url), 'utf8'))
  checkPin(pinnedVersion(dockerfile), pkg.devDependencies['@playwright/test'])
})

const goodStep = 'RUN set -eu; \\\n    npx -y "playwright@${PLAYWRIGHT_VERSION}" screenshot --browser=chromium x y; \\\n    test -s y\n'

test('instructions joins continued lines and drops comments', () => {
  assert.deepEqual(instructions('# USER 2\nFROM x\n\nRUN a; \\\n  # note\n  b\nuser 1000\n'), [
    { name: 'FROM', args: 'x' },
    { name: 'RUN', args: 'a;    b' },
    { name: 'USER', args: '1000' },
  ])
})

test('browserStepProblems accepts a last step that starts the browser', () => {
  assert.deepEqual(browserStepProblems(`FROM x\nUSER root\nRUN a\nUSER 1000\n${goodStep}`), [])
})

test('browserStepProblems wants the step last', () => {
  const want = [/last instruction is not a RUN/]
  for (const dockerfile of [`FROM x\n${goodStep}USER 1000\n`, `FROM x\nUSER 1000\n${goodStep}COPY a b\n`, '']) {
    assertProblems(dockerfile, want)
  }
  assertProblems(`FROM x\nUSER 1000\n${goodStep}RUN rm -rf /opt/ms-playwright\n`, [/does not start Chromium/, /swallows/])
})

test('browserStepProblems wants the user of the pods', () => {
  assertProblems(`FROM x\nUSER 1000\nUSER root\n${goodStep}`, [/USER root, not 1000/])
  assertProblems(`FROM x\n${goodStep}`, [/USER undefined, not 1000/])
})

test('browserStepProblems wants the pinned version and no second browser', () => {
  const head = 'FROM x\nUSER 1000\n'
  assertProblems(head + goodStep.replace('${PLAYWRIGHT_VERSION}', 'latest'), [/does not start Chromium/])
  assertProblems(head + goodStep.replace('npx', 'npx playwright@1 install chromium; npx'), [/installs a browser/])
})

test('browserStepProblems finds a swallowed failure', () => {
  const head = 'FROM x\nUSER 1000\n'
  for (const step of [
    goodStep.replace(' x y;', ' x y || true;'),
    goodStep.replace('test -s y', 'true'),
    goodStep.replace('set -eu; ', ''),
    goodStep.replace('set -eu;', 'set -eu; set +e;'),
  ]) {
    assertProblems(head + step, [/swallows a failure/])
  }
})

function assertProblems(dockerfile, want) {
  const got = browserStepProblems(dockerfile)
  assert.equal(got.length, want.length, `problems: ${got.join('; ')}`)
  want.forEach((re, i) => assert.match(got[i], re))
}

test('Dockerfile.agent-web starts its browser as the last build step', () => {
  const dockerfile = readFileSync(new URL('../../Dockerfile.agent-web', import.meta.url), 'utf8')
  assert.deepEqual(browserStepProblems(dockerfile), [])
})
