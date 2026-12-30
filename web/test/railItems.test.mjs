// Tests of src/railItems.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { openSets, railItems, railNewPlan } from '../src/railItems.ts'
import { stateDot } from '../src/workState.ts'

// The badge of a count of what needs you.
const orange = { color: 'warning', variant: 'soft', class: 'bg-(--tone-warning-bg) text-(--tone-warning-fg)' }

const project = (name, over = {}) => ({ namespace: 'agents', name, state: { state: 'idle' }, ...over })
const set = (name, over = {}) => ({ namespace: 'agents', name, counts: { active: 2 }, ...over })
const all = { history: true, plans: true, research: true }
const now = Date.parse('2026-12-29T14:00:00Z')
const input = (over = {}) => ({ now, path: '/', inboxCount: 0, projects: [], projectSets: [], researches: [], features: all, ...over })
const labels = (items) => items.map((i) => i.label)
const find = (groups, label) => groups.flat().flatMap((i) => [i, ...(i.children ?? [])]).find((i) => i.label === label)

test('railItems: the pages, Projects and Research groups', () => {
  const g = railItems(input())
  assert.equal(g.length, 3)
  assert.deepEqual(labels(g[0]), ['Inbox', 'Map', 'Overview', 'Metrics', 'Plans'])
  assert.deepEqual(
    g[0].map((i) => i.to),
    ['/inbox', '/map', '/', '/metrics', '/plans'],
  )
  for (const i of g[0]) assert.match(i.icon, /^i-lucide-/)
  assert.deepEqual(g[1][0], { label: 'Projects', type: 'label' })
  assert.deepEqual(g[2][0], { label: 'Research', type: 'label' })
})

test('railItems: features leave out Metrics, Plans and the Research group', () => {
  const g = railItems(input({ features: { history: false, plans: false, research: false } }))
  assert.equal(g.length, 2)
  assert.deepEqual(labels(g[0]), ['Inbox', 'Map', 'Overview'])
})

test('railItems: the inbox badge carries the count in the danger tone, none at 0', () => {
  assert.equal(find(railItems(input()), 'Inbox').badge, undefined)
  assert.deepEqual(find(railItems(input({ inboxCount: 3 })), 'Inbox').badge, { label: '3', ...orange })
})

test('railItems: collapsed, the pages only, the inbox count on the icon', () => {
  const g = railItems(input({ collapsed: true, inboxCount: 4, projects: [project('shop')] }))
  assert.equal(g.length, 1)
  assert.deepEqual(labels(g[0]), ['Inbox', 'Map', 'Overview', 'Metrics', 'Plans'])
  assert.deepEqual(g[0][0].chip, { text: 4, size: '3xl', ui: { base: 'bg-(--accent-2) text-(--on-accent-2)' } })
  assert.equal(railItems(input({ collapsed: true })).at(0)[0].chip, undefined)
  assert.equal(railItems(input({ inboxCount: 4 })).at(0)[0].chip, undefined, 'expanded: the badge, no chip')
})

test('railItems: collapsed, the hidden labels become the accessible names', () => {
  const names = (g) => g[0].map((i) => i['aria-label'])
  assert.deepEqual(names(railItems(input({ collapsed: true, inboxCount: 4 }))), ['Inbox (4)', 'Map', 'Overview', 'Metrics', 'Plans'])
  assert.deepEqual(names(railItems(input({ collapsed: true }))), ['Inbox', 'Map', 'Overview', 'Metrics', 'Plans'])
  assert.deepEqual(names(railItems(input({ inboxCount: 4 }))), [undefined, undefined, undefined, undefined, undefined], 'expanded: the label is the name')
})

test('railItems: one item per project with its state, count and active state', () => {
  const g = railItems(
    input({
      path: '/projects/agents/shop/milestones/3',
      projects: [
        project('shop', {
          state: {
            state: 'needsYou',
            needs: { count: 2, issueIID: 7 },
            runs: 1,
            run: { state: 'working', issueIID: 5, task: 't', since: '2026-12-29T13:48:00Z' },
            milestone: { iid: 3, title: 'M', merged: 4, total: 9, next: 3 },
          },
        }),
        project('docs', { state: { state: 'waiting', wait: { kind: 'ci', issueIID: 9, since: '2026-12-29T13:52:00Z' } } }),
        project('infra'),
      ],
    }),
  )
  const [shop, docs, infra] = g[1].slice(1)
  assert.deepEqual(labels([shop, docs, infra]), ['shop', 'docs', 'infra'])
  assert.equal(shop.to, '/projects/agents/shop')
  assert.equal(shop.icon, 'i-lucide-folder-git-2')
  assert.equal(shop.active, true, 'lit on a page below it')
  assert.equal(docs.active, false)
  assert.deepEqual(shop.chip, { ui: { base: stateDot.needsYou } })
  assert.deepEqual(docs.chip, { ui: { base: stateDot.waiting } })
  assert.deepEqual(infra.chip, { ui: { base: stateDot.idle } })
  assert.deepEqual(shop.badge, { label: '2', ...orange })
  assert.equal(infra.badge, undefined)
  assert.deepEqual(shop.lines, ['Needs you: 2 · working on #5 for 12m', '4 of 9 merged · 3 next'])
  assert.deepEqual(docs.lines, ['Waiting for CI on #9 for 8m'])
  assert.deepEqual(infra.lines, ['Idle'])
})

test('railItems: a project path is not a prefix match on its name', () => {
  const g = railItems(input({ path: '/projects/agents/shop-two', projects: [project('shop'), project('shop-two')] }))
  assert.deepEqual(
    g[1].slice(1).map((i) => i.active),
    [false, true],
  )
})

test('railItems: a set is a trigger with its children, open when the route is inside', () => {
  const projects = [project('ai-operator'), project('b', { set: 'jo' }), project('a', { set: 'jo' })]
  const sets = [set('jo', { lastDiscoveryTime: '2026-11-20T08:00:00Z' })]
  const outside = railItems(input({ path: '/inbox', projects, projectSets: sets }))
  assert.deepEqual(labels(outside[1]), ['Projects', 'ai-operator', 'jo'])
  const jo = outside[1][2]
  assert.equal(jo.type, 'trigger')
  assert.equal(jo.slot, 'set')
  assert.equal(jo.to, undefined, 'a set has no page')
  assert.equal(jo.value, 'set:agents/jo')
  assert.equal(jo.defaultOpen, false)
  assert.equal(jo.description, '2 active')
  assert.equal(jo.discoveredAt, '2026-11-20T08:00:00Z')
  assert.equal(jo.problem, null)
  assert.deepEqual(labels(jo.children), ['a', 'b'])
  assert.deepEqual(
    jo.children.map((c) => c.to),
    ['/projects/agents/a', '/projects/agents/b'],
  )
  assert.deepEqual(openSets(outside), [])

  const inside = railItems(input({ path: '/projects/agents/b/tasks/t1', projects, projectSets: sets }))
  const open = inside[1][2]
  assert.equal(open.defaultOpen, true)
  assert.deepEqual(
    open.children.map((c) => c.active),
    [false, true],
  )
  assert.deepEqual(openSets(inside), ['set:agents/jo'])
})

test('railItems: running first, then by last activity; active sets below, an empty set last', () => {
  const at = (h) => new Date(Date.parse('2026-12-18T12:00:00Z') - h * 3600_000).toISOString()
  const projects = [
    project('aardvark'),
    project('alpha', { lastActivityAt: at(24) }),
    project('beta', { lastActivityAt: at(1) }),
    project('gamma', { state: { state: 'working', runs: 1, run: { state: 'working', issueIID: 5, task: 't' } }, lastActivityAt: at(30) }),
    project('e1', { set: 'eta', lastActivityAt: at(24) }),
    project('z1', { set: 'zeta', lastActivityAt: at(2) }),
    project('z2', { set: 'zeta', state: { state: 'working', runs: 1, run: { state: 'working', issueIID: 5, task: 't' } }, lastActivityAt: at(5) }),
  ]
  const sets = [set('alpha-set'), set('eta'), set('zeta')]
  const g = railItems(input({ projects, projectSets: sets }))
  assert.deepEqual(labels(g[1]), ['Projects', 'gamma', 'beta', 'alpha', 'aardvark', 'zeta', 'eta', 'alpha-set'])
  assert.deepEqual(labels(find(g, 'zeta').children), ['z2', 'z1'])
})

test('railItems: a set with a False condition carries the problem', () => {
  const sets = [set('jo', { conditions: [{ type: 'Ready', status: 'False', reason: 'NoToken' }] })]
  assert.equal(find(railItems(input({ projectSets: sets })), 'jo').problem, 'NoToken')
})

test('railItems: no projects says so; not loaded says nothing', () => {
  assert.deepEqual(labels(railItems(input())[1]), ['Projects', 'No projects'])
  assert.deepEqual(labels(railItems(input({ projects: null, projectSets: null }))[1]), ['Projects'])
})

test('railItems: research items with their sub-line, then All research', () => {
  const g = railItems(
    input({
      path: '/research/agents/news/runs/7',
      researches: [
        { namespace: 'agents', name: 'news', schedule: '15 7 * * *', timeZone: 'Europe/Berlin', phase: 'Succeeded', oneOff: false },
        { namespace: 'agents', name: 'scan', phase: 'Running', schedule: '0 * * * *', oneOff: false },
        { namespace: 'agents', name: 'once', oneOff: true },
      ],
    }),
  )
  const r = g[2]
  assert.deepEqual(labels(r), ['Research', 'news', 'scan', 'once', 'All research'])
  assert.equal(r[1].to, '/research/agents/news')
  assert.equal(r[1].icon, 'i-lucide-flask-conical')
  assert.equal(r[1].active, true, 'lit on its runs')
  assert.deepEqual(
    r.slice(1, 4).map((i) => i.description),
    ['daily at 07:15 Europe/Berlin', 'running', 'one-off'],
  )
  assert.equal(r[1].hint, '15 7 * * * Europe/Berlin', 'the raw cron in the tooltip')
  const raw = railItems(input({ researches: [{ namespace: 'a', name: 'r', schedule: '0 0 1 * *', oneOff: false }] }))[2][1]
  assert.equal(raw.description, '0 0 1 * *', 'a form without words shows raw')
  assert.deepEqual(
    r.slice(1, 4).map((i) => i.chip),
    [{ color: 'success' }, { color: 'info' }, undefined],
  )
  assert.equal(r[4].to, '/research')
  assert.equal(r[4].active, false)
  assert.equal(railItems(input({ path: '/research' }))[2].at(-1).active, true)
})

test('railItems: the active page from the path', () => {
  const active = (path) => railItems(input({ path }))[0].filter((i) => i.active).map((i) => i.label)
  assert.deepEqual(active('/'), ['Overview'])
  assert.deepEqual(active('/inbox'), ['Inbox'])
  assert.deepEqual(active('/metrics'), ['Metrics'])
  assert.deepEqual(active('/plans'), ['Plans'])
  assert.deepEqual(active('/projects/agents/shop/plans'), [])
})

test('railItems: every link calls onSelect, labels and triggers do not', () => {
  const onSelect = () => {}
  const g = railItems(input({ onSelect, projects: [project('b', { set: 'jo' })], projectSets: [set('jo')], researches: [{ namespace: 'a', name: 'r', oneOff: true }] }))
  for (const i of g.flat().flatMap((i) => [i, ...(i.children ?? [])])) {
    assert.equal(i.onSelect, i.to ? onSelect : undefined, i.label)
  }
})

test('railNewPlan: the New plan button with the plans feature, collapsed and expanded', () => {
  const want = { label: 'New plan', icon: 'i-lucide-plus', to: '/plans/new', 'aria-label': 'New plan' }
  assert.deepEqual(railNewPlan(input()), want)
  assert.deepEqual(railNewPlan(input({ collapsed: true })), want)
})

test('railNewPlan: none without the plans feature', () => {
  assert.equal(railNewPlan(input({ features: { ...all, plans: false } })), null)
  assert.equal(railNewPlan(input({ features: { ...all, plans: false }, collapsed: true })), null)
})

test('railItems: Dependencies after Plans only with the feature', () => {
  assert.deepEqual(labels(railItems(input({ features: { ...all, dependencies: true } }))[0]), ['Inbox', 'Map', 'Overview', 'Metrics', 'Plans', 'Dependencies'])
  const d = find(railItems(input({ path: '/dependencies', features: { ...all, dependencies: true } })), 'Dependencies')
  assert.equal(d.icon, 'i-lucide-package')
  assert.equal(d.to, '/dependencies')
  assert.equal(d.active, true)
  assert.equal(find(railItems(input()), 'Dependencies'), undefined)
})

test('railItems: Dependencies carries the count of waiting merge requests like the Inbox', () => {
  const deps = { ...all, dependencies: true }
  assert.equal(find(railItems(input({ features: deps })), 'Dependencies').badge, undefined)
  assert.deepEqual(find(railItems(input({ features: deps, waiting: 2 })), 'Dependencies').badge, { label: '2', ...orange })
  const collapsed = find(railItems(input({ features: deps, waiting: 2, collapsed: true })), 'Dependencies')
  assert.deepEqual(collapsed.chip, { text: 2, size: '3xl', ui: { base: 'bg-(--accent-2) text-(--on-accent-2)' } })
  assert.equal(collapsed['aria-label'], 'Dependencies (2)')
})

test('railItems: Lessons right after Dependencies, without a badge, only with the feature', () => {
  const features = { ...all, dependencies: true, lessons: true }
  assert.deepEqual(labels(railItems(input({ features }))[0]), ['Inbox', 'Map', 'Overview', 'Metrics', 'Plans', 'Dependencies', 'Lessons'])
  const l = find(railItems(input({ path: '/lessons', inboxCount: 3, features })), 'Lessons')
  assert.equal(l.to, '/lessons')
  assert.equal(l.active, true)
  assert.equal(l.badge, undefined)
  assert.equal(find(railItems(input()), 'Lessons'), undefined)
})

test('railItems: Jobs right after Dependencies, only with the feature', () => {
  const features = { ...all, dependencies: true, jobs: true, lessons: true }
  assert.deepEqual(labels(railItems(input({ features }))[0]).slice(5), ['Dependencies', 'Jobs', 'Lessons'])
  assert.equal(find(railItems(input({ path: '/jobs', features })), 'Jobs').active, true)
  assert.equal(find(railItems(input()), 'Jobs'), undefined)
})
