// Tests of src/searchItems.ts: npm test.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { paletteGroups, searchQuery } from '../src/searchItems.ts'

const data = {
  projects: [{ namespace: 'ns', name: 'app' }],
  milestones: [{ namespace: 'ns', project: 'app', iid: 19, title: 'Refresh' }],
  results: [
    { namespace: 'ns', project: 'app', task: 't-b', title: 'Second', issueIID: 12, mergeRequestIID: 34 },
    { namespace: 'ns', project: 'app', task: 't-a', title: 'First', issueIID: 5 },
  ],
  features: [],
}
const by = (g, id) => g.find((x) => x.id === id)

test('group order and per-kind labels and routes', () => {
  const g = paletteGroups(data)
  assert.deepEqual(g.map((x) => x.label), ['Projects', 'Milestones', 'Issues & MRs', 'Pages', 'Metrics'])
  assert.deepEqual(by(g, 'projects').items[0].to, { name: 'stream-project', params: { namespace: 'ns', name: 'app' } })
  const m = by(g, 'milestones').items[0]
  assert.equal(m.label, '%19 Refresh')
  assert.equal(m.suffix, 'app')
  assert.deepEqual(m.to, { name: 'stream-milestone', params: { namespace: 'ns', name: 'app', iid: 19 } })
  for (const x of g.flatMap((y) => y.items)) assert.ok(x.icon && x.to)
})

test('issue results keep server order and are not re-filtered', () => {
  const i = by(paletteGroups(data), 'issues')
  assert.equal(i.ignoreFilter, true)
  assert.deepEqual(i.items.map((x) => x.label), ['#12 Second', '#5 First'])
  assert.equal(i.items[0].suffix, '!34 app')
  assert.equal(i.items[1].suffix, 'app')
  assert.deepEqual(i.items[0].to, { name: 'task', params: { namespace: 'ns', name: 'app', task: 't-b' } })
})

test('pages are gated by features', () => {
  const pages = (features) => by(paletteGroups({ ...data, features }), 'pages').items.map((x) => x.label)
  assert.deepEqual(pages([]), ['Inbox', 'Map', 'Overview'])
  assert.deepEqual(pages([{ name: 'history' }, { name: 'research' }]), ['Inbox', 'Map', 'Overview', 'Metrics', 'Research'])
})

test('the Metrics sections with the history feature, on their tab, keeping the open page\'s filters', () => {
  const sections = (a) => by(paletteGroups({ ...data, ...a }), 'metrics').items
  assert.deepEqual(sections({}), [])
  const features = [{ name: 'history' }]
  const pauses = (a) => sections({ features, ...a }).find((x) => x.label === 'Pauses')
  assert.equal(pauses().suffix, 'Speed')
  assert.match(pauses().words, /stuck/)
  assert.deepEqual(pauses().to, { name: 'metrics', query: { tab: 'speed' }, hash: '#metrics-pauses' })
  assert.deepEqual(pauses({ metrics: { range: '7d', group: 'project', project: 'ns/app' } }).to.query, { range: '7d', project: 'ns/app', tab: 'speed' })
  // A tab's short form of another tab's section is not listed twice.
  assert.equal(sections({ features }).filter((x) => /Spend/.test(x.label)).length, 1)
})

test('Plans is in Pages with the plans feature, Plan milestone also needs an open project', () => {
  const pages = (features, project) => by(paletteGroups({ ...data, features, project }), 'pages').items
  const plansOnly = pages([{ name: 'plans' }], null)
  assert.deepEqual(plansOnly.map((x) => x.label), ['Inbox', 'Map', 'Overview', 'Plans'])
  assert.deepEqual(plansOnly.at(-1).to, { name: 'all-plans' })
  assert.equal(plansOnly.at(-1).icon, 'i-lucide-flag')
  assert.deepEqual(
    pages([], { namespace: 'ns', name: 'app' }).map((x) => x.label),
    ['Inbox', 'Map', 'Overview'],
  )
  const withProject = pages([{ name: 'plans' }], { namespace: 'ns', name: 'app' })
  assert.deepEqual(
    withProject.map((x) => x.label),
    ['Inbox', 'Map', 'Overview', 'Plans', 'Plan milestone'],
  )
  // Plan milestone opens the project's Plans tab.
  assert.deepEqual(withProject.at(-1).to, {
    name: 'stream-project',
    params: { namespace: 'ns', name: 'app' },
    query: { tab: 'plans' },
  })
})

test('searchQuery needs two characters after trimming', () => {
  assert.equal(searchQuery(' a '), null)
  assert.equal(searchQuery(' ab '), 'ab')
  assert.equal(searchQuery(''), null)
})
