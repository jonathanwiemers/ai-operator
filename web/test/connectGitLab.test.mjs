// Tests of src/connectGitLab.ts with the errors of src/client.ts, loaded
// through Vite as their imports have no file extension: npm test.
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { createServer } from 'vite'

let vite, client, connectGitLab
const realFetch = globalThis.fetch
before(async () => {
  vite = await createServer({ configFile: false, logLevel: 'error', appType: 'custom', optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, ws: false, watch: null } })
  client = await vite.ssrLoadModule('/src/client.ts')
  ;({ connectGitLab } = await vite.ssrLoadModule('/src/connectGitLab.ts'))
})
after(async () => {
  globalThis.fetch = realFetch
  await vite?.close()
})

const back = '/projects/team-a/shop?tab=loose'
async function failure(load, status, body) {
  globalThis.fetch = async () => new Response(body, { status })
  return load('team-a', 'shop').then(() => assert.fail('no error'), (e) => e)
}

test('the open issues keep the message and the login path of the server', async () => {
  const e = await failure(client.getLooseOpenIssues, 409, JSON.stringify({ error: 'connect your GitLab account first', login: '/gitlab/login' }))
  assert.equal(e.message, 'connect your GitLab account first')
  const [button] = connectGitLab(e, back)
  assert.equal(button.label, 'Connect GitLab')
  assert.equal(button.to, `/gitlab/login?return=${encodeURIComponent(back)}`)
})

test('no Connect GitLab without a safe login path', async () => {
  const e = await failure(client.getLooseOpenIssues, 502, JSON.stringify({ error: 'GitLab did not return the issues' }))
  assert.equal(e.message, 'GitLab did not return the issues')
  assert.equal(connectGitLab(e, back), undefined)
  for (const login of ['//evil.example/login', 'https://evil.example/', 7]) {
    assert.equal(connectGitLab(await failure(client.getLooseOpenIssues, 409, JSON.stringify({ error: 'x', login })), back), undefined)
  }
  assert.equal(connectGitLab(new Error('x'), back), undefined)
})

test('the queue shows the message of the server, or its status without one', async () => {
  assert.equal((await failure(client.getLooseIssues, 500, '{"error":"the cluster does not answer"}')).message, 'the cluster does not answer')
  assert.equal((await failure(client.getLooseIssues, 502, '<html>')).message, 'The server answered 502.')
})
