// Tests of src/useLooseLink.ts without a browser: npm test. The scrolling
// itself is checked in e2e/loose-issues.spec.ts.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createSSRApp, effectScope, ref, shallowRef } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { useLooseLink } from '../src/useLooseLink.ts'

// tick lets the watcher, its frame (setImmediate, below) and the scroll run.
// It counts turns of the event loop: on a busy machine a timer can fire first.
const tick = async () => {
  for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r))
}

// tab is a tab opened at hash: rows are the element ids it shows, scrolls the
// ids it scrolled to.
async function tab(t, hash, rows) {
  const globals = { CSS: { escape: (s) => s }, requestAnimationFrame: (fn) => setImmediate(fn) }
  for (const [k, value] of Object.entries(globals)) Object.defineProperty(globalThis, k, { value, configurable: true })
  t.mock.method(console, 'warn', () => {}) // onBeforeUnmount outside a component
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: {} }] })
  await router.push(`/${hash}`)
  const app = createSSRApp({})
  app.use(router)
  const s = { data: ref(0), rows, scrolls: [], router }
  const root = shallowRef({
    getAnimations: () => [],
    querySelector: (q) => {
      const id = /"(.*)"/.exec(q)[1]
      return s.rows.includes(id) ? { scrollIntoView: () => s.scrolls.push(id) } : null
    },
  })
  const scope = effectScope()
  t.after(() => {
    scope.stop()
    for (const k of Object.keys(globals)) delete globalThis[k]
  })
  app.runWithContext(() => scope.run(() => useLooseLink(root, () => s.data.value, () => {})))
  await tick()
  return s
}

test('a link scrolls once; a live update does not scroll again, a new or repeated link does', async (t) => {
  const s = await tab(t, '#loose-1', ['loose-1', 'loose-2'])
  assert.deepEqual(s.scrolls, ['loose-1'])
  s.data.value++
  await tick()
  assert.deepEqual(s.scrolls, ['loose-1'])
  await s.router.push('/#loose-2')
  await tick()
  await s.router.push('/#loose-2')
  await tick()
  assert.deepEqual(s.scrolls, ['loose-1', 'loose-2', 'loose-2'])
})

test('a row that shows later is scrolled to then, once', async (t) => {
  const s = await tab(t, '#loose-3', [])
  assert.deepEqual(s.scrolls, [])
  s.rows = ['loose-3']
  s.data.value++
  await tick()
  s.data.value++
  await tick()
  assert.deepEqual(s.scrolls, ['loose-3'])
})
