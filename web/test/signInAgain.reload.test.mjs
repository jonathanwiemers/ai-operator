// reloadDesk runs every before-sign-in hook, also after one throws, then reloads.
import assert from 'node:assert/strict'
import { test } from 'node:test'

test('reloadDesk runs the hooks, then reloads', async () => {
  const calls = []
  globalThis.window = { location: { reload: () => calls.push('reload') } }
  const { onBeforeSignIn, reloadDesk } = await import('../src/signInAgain.ts')
  onBeforeSignIn(() => {
    calls.push('a')
    throw new Error('x')
  })
  onBeforeSignIn(() => calls.push('b'))
  reloadDesk()
  assert.deepEqual(calls, ['a', 'b', 'reload'])
})
