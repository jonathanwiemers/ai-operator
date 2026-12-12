// Conventions check over web/src: npm test. Report-only rules print their
// hits and pass; set `enforce: true` to make a rule fail the test.
import assert from 'node:assert/strict'
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { join, relative, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import { test } from 'node:test'
import {
  apiCalls,
  htmlInjection,
  liveRegions,
  positiveTabindex,
  rawControls,
  rawColours,
  rawScrolls,
  rawFontSizes,
  rawRadii,
  rawShadows,
  silentDots,
  stripComments,
  strayBreakpoints,
  uppercaseUses,
} from './conventions.mjs'

const SRC = fileURLToPath(new URL('../src', import.meta.url))

// `skip`: files (relative to src, with /) where the rule does not apply.
const RULES = [
  { name: 'html-injection', enforce: true, find: htmlInjection, skip: [] },
  { name: 'raw-colour', enforce: true, find: rawColours, skip: ['style.css'] },
  { name: 'api-call-outside-client', enforce: true, find: apiCalls, skip: ['client.ts'] },
  { name: 'breakpoint', enforce: true, find: strayBreakpoints, skip: [] },
  // Nuxt UI first (docs/contributing/web-ui.md, "UI kit"): skip only the
  // files of documented custom components that need a raw control.
  { name: 'raw-control', enforce: true, find: rawControls, skip: [] },
  // The tab order follows the page (Decision 6 of
  // docs/specs/desk-accessible.spec.md): no tabindex above 0.
  { name: 'positive-tabindex', enforce: true, find: positiveTabindex, skip: [] },
  // One announcer (Decision 7): no aria-live but its regions in App.vue.
  { name: 'ad-hoc-live-region', enforce: true, find: liveRegions, skip: ['App.vue'] },
  // Not by colour alone (Decision 8): a Badge dot has slot text or a label.
  { name: 'silent-dot', enforce: true, find: silentDots, skip: [] },
  // One vertical scroller, the page body (docs/contributing/web-ui.md,
  // "Scrolling and order"): a scroller outside the allow-list fails.
  { name: 'raw-scroll', enforce: true, find: rawScrolls, skip: [] },
  // The quiet look (docs/contributing/web-ui.md#conventions-check, Decision 12
  // of docs/specs/desk-quiet-look.spec.md): the skip lists only shrink, see
  // `skip entries still have hits`.
  { name: 'raw-font-size', enforce: true, find: rawFontSizes, skip: [
    'style.css',
    'components/Board.vue',
    'components/BudgetsSection.vue',
    'components/ChatAnswers.vue',
    'components/ChatTurn.vue',
    'components/CommandStatus.vue',
    'components/CompanionsList.vue',
    'components/Composer.vue',
    'components/ContextChart.vue',
    'components/ContextLayout.vue',
    'components/Conversation.vue',
    'components/DecisionCard.vue',
    'components/DecisionChain.vue',
    'components/DecisionRevisit.vue',
    'components/DependenciesTable.vue',
    'components/EngineUsage.vue',
    'components/InboxList.vue',
    'components/IssueStream.vue',
    'components/LiveTranscript.vue',
    'components/LooseIssues.vue',
    'components/LooseNeeds.vue',
    'components/LoosePilotChat.vue',
    'components/LooseProblemHistory.vue',
    'components/Markdown.vue',
    'components/MetricsBreakdown.vue',
    'components/MetricsCode.vue',
    'components/MetricsContext.vue',
    'components/MetricsFlow.vue',
    'components/MetricsPauses.vue',
    'components/MilestoneIssues.vue',
    'components/MilestoneList.vue',
    'components/MilestonePanel.vue',
    'components/MilestoneRetro.vue',
    'components/MilestoneRow.vue',
    'components/MilestoneSections.vue',
    'components/MostExpensive.vue',
    'components/NoteThread.vue',
    'components/NowNext.vue',
    'components/NowRail.vue',
    'components/OverviewPanel.vue',
    'components/OverviewTimeline.vue',
    'components/PauseCard.vue',
    'components/PauseCardCompact.vue',
    'components/PlanCreateDialog.vue',
    'components/PlanDecisionCard.vue',
    'components/PlanDraftTab.vue',
    'components/PlanList.vue',
    'components/PlanRow.vue',
    'components/PlanSources.vue',
    'components/PlanUsage.vue',
    'components/ProblemFacts.vue',
    'components/ProblemThread.vue',
    'components/ProjectCards.vue',
    'components/ProjectFinishing.vue',
    'components/ProjectHistory.vue',
    'components/ProjectPanel.vue',
    'components/ProjectQueue.vue',
    'components/PromptCard.vue',
    'components/QueueList.vue',
    'components/ResearchResult.vue',
    'components/SpendPanel.vue',
    'components/TaskBody.vue',
    'components/TaskCard.vue',
    'components/TaskLogs.vue',
    'components/TranscriptLine.vue',
    'components/TurnSources.vue',
    'components/WhereItGoes.vue',
    'components/WhereItStands.vue',
    'components/WhereItStandsNeed.vue',
    'components/blocks/HeadingBlock.vue',
    'components/blocks/ItemsBlock.vue',
    'components/cockpit/CockpitComposer.vue',
    'components/cockpit/CockpitDecision.vue',
    'components/cockpit/CockpitPart.vue',
    'components/cockpit/CockpitStep.vue',
    'components/cockpit/ProjectPinned.vue',
    'components/stream/EventCard.vue',
    'ui/SwipeTabs.vue',
    'ui/Timeline.vue',
    'ui/charts/ChartLegend.vue',
    'views/Dashboard.vue',
    'views/Dependency.vue',
    'views/Issue.vue',
    'views/Metrics.vue',
    'views/PlanNew.vue',
    'views/Research.vue',
    'views/ResearchNew.vue',
    'views/ResearchRun.vue',
    'views/Researches.vue',
    'views/Stream.vue',
  ] },
  { name: 'raw-radius', enforce: true, find: rawRadii, skip: [
    'style.css',
    'components/Composer.vue',
    'components/ContextChart.vue',
    'components/Markdown.vue',
    'components/ModelBar.vue',
    'components/ProjectHistory.vue',
    'components/SpendPanel.vue',
    'components/TranscriptLine.vue',
    'components/stream/EventCard.vue',
    'views/SignIn.vue',
  ] },
  { name: 'raw-shadow', enforce: true, find: rawShadows, skip: [
    'style.css',
    'components/Composer.vue',
    'components/DecisionCard.vue',
  ] },
  { name: 'uppercase', enforce: true, find: uppercaseUses, skip: [
    'style.css',
    'components/Board.vue',
    'components/Composer.vue',
    'components/DecisionCard.vue',
    'components/IssueStream.vue',
    'components/MilestoneDecisions.vue',
    'components/MilestoneIssues.vue',
    'components/MilestoneList.vue',
    'components/NowNext.vue',
    'components/PlanDecisionCard.vue',
    'components/ProjectHistory.vue',
    'components/cockpit/CockpitDecision.vue',
    'ui/Timeline.vue',
    'views/Stream.vue',
  ] },
]
const QUIET = ['raw-font-size', 'raw-radius', 'raw-shadow', 'uppercase']

const HINTS = { 'raw-scroll': ' (see docs/contributing/web-ui.md#scrolling-and-order)' }

function files(dir) {
  const out = []
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, e.name)
    if (e.isDirectory()) {
      if (e.name !== 'generated') out.push(...files(p))
    } else if (/\.(vue|ts|css)$/.test(e.name)) out.push(p)
  }
  return out
}

// Line numbers of the rule's hits in one file, or null when the rule does not
// scan that kind of file. Shared by hitsOf and the skip-list check.
function fileHits(rule, f) {
    const ext = f.slice(f.lastIndexOf('.') + 1)
    // Colours and breakpoints are a CSS matter, calls and HTML a script one.
    if (rule.name === 'raw-colour' || rule.name === 'breakpoint') {
      if (ext === 'ts') return null
    } else if (rule.name === 'raw-control') {
      if (ext !== 'vue') return null
    } else if (rule.name === 'raw-scroll') {
      if (ext === 'ts') return null
    } else if (!QUIET.includes(rule.name) && ext === 'css') return null
    return rule.find(stripComments(readFileSync(f, 'utf8'), ext))
}

function hitsOf(rule) {
  const hits = []
  for (const f of files(SRC)) {
    const rel = relative(SRC, f).split(sep).join('/')
    if (rule.skip.includes(rel)) continue
    for (const line of fileHits(rule, f) ?? []) hits.push(`${rel}:${line} ${rule.name}${HINTS[rule.name] ?? ''}`)
  }
  return hits
}

for (const rule of RULES) {
  test(`conventions: ${rule.name}${rule.enforce ? '' : ' (report only)'}`, (t) => {
    const hits = hitsOf(rule)
    for (const h of hits) t.diagnostic(h)
    t.diagnostic(`${rule.name}: ${hits.length} hit(s)`)
    if (!rule.enforce) for (const h of hits) console.warn(`warning: ${h}`)
    if (rule.enforce) assert.deepEqual(hits, [])
  })
}

// A skip entry names a file that exists: a renamed or deleted component
// does not leave a stale exception behind.
test('conventions: skip entries exist', () => {
  for (const rule of RULES) {
    for (const rel of rule.skip) assert.ok(existsSync(join(SRC, ...rel.split('/'))), `${rule.name} skips a missing file: ${rel}`)
  }
})

// A skip list of the quiet-look rules only shrinks: a skipped file with no
// hit left must leave the list.
test('conventions: skip entries still have hits', () => {
  for (const name of QUIET) {
    const rule = RULES.find((r) => r.name === name)
    for (const rel of rule.skip) {
      if (rel === 'style.css') continue
      const n = fileHits(rule, join(SRC, ...rel.split('/')))?.length ?? 0
      assert.ok(n > 0, `${rule.name}: ${rel} has no hit left, remove the entry from its skip list`)
    }
  }
})

test('conventions: the quiet-look rules are enforced', () => {
  for (const name of QUIET) {
    const rule = RULES.find((r) => r.name === name)
    assert.equal(rule.enforce, true)
    assert.ok(rule.skip.includes('style.css'), `${name} skips style.css`)
  }
})

// A new text-[11px] in a file not on the list fails npm test.
test('conventions: raw-font-size catches a new file', () => {
  const rule = RULES.find((r) => r.name === 'raw-font-size')
  assert.equal(rule.enforce, true)
  assert.ok(!rule.skip.includes('views/NewPage.vue'))
  assert.deepEqual(rule.find('<template>\n  <p class="text-[11px]">x</p>\n</template>'), [2])
})

// A raw <button> in a view fails npm test.
test('conventions: raw-control is enforced on views', () => {
  const rule = RULES.find((r) => r.name === 'raw-control')
  assert.equal(rule.enforce, true)
  assert.ok(!rule.skip.some((f) => f.startsWith('views/')), 'no view is skipped')
  assert.deepEqual(rule.find('<template>\n  <button type="button" @click="go">Go</button>\n</template>'), [2])
})

// A new inner scroll area (a height cap with overflow-y-auto) fails npm test.
test('conventions: raw-scroll is enforced', () => {
  const rule = RULES.find((r) => r.name === 'raw-scroll')
  assert.equal(rule.enforce, true)
  assert.deepEqual(rule.skip, [], 'no file is skipped: use a data-scroll kind')
  assert.deepEqual(rule.find('<template>\n  <div class="card max-h-60 overflow-y-auto" />\n</template>'), [2])
})

test('matchers: colours', () => {
  assert.deepEqual(rawColours('a { color: #fff; }\nb { c: #a1b2c3d4 }\nd { e: rgba(0,0,0,.5) }'), [1, 2, 3])
  assert.deepEqual(rawColours('a { color: var(--fg) } &#123;'), [])
  assert.deepEqual(rawColours(stripComments('/* #fff */\na { c: red } // #000', 'ts')), [])
})

test('matchers: raw controls', () => {
  const tpl = (body) => `<template>\n${body}\n</template>`
  assert.deepEqual(rawControls(tpl('<button>a</button>\n<button class="x">b</button>')), [2, 3])
  assert.deepEqual(rawControls(tpl('<select>\n</select>\n<textarea />\n<progress />')), [2, 4, 5])
  assert.deepEqual(rawControls(tpl('<input type="checkbox">\n<input class="a" type="range">\n<input type=radio>')), [2, 3, 4])
  assert.deepEqual(rawControls(tpl('<UButton />\n<USelect />\n<UTextarea />\n<buttonish />\n<input type="text">\n<input>')), [])
  assert.deepEqual(rawControls(stripComments(tpl('<!-- <button> -->\n<p/>'), 'vue')), [])
  assert.deepEqual(rawControls("<script setup>\nconst a = '<button>'\nconst b = `x\n<select>`\n</script>\n<template><p/></template>"), [])
})

test('matchers: html injection', () => {
  assert.deepEqual(htmlInjection('<div v-html="x"/>\nel.innerHTML = 1'), [1, 2])
  assert.deepEqual(htmlInjection('const s = "safe"'), [])
})

test('matchers: api calls', () => {
  assert.deepEqual(apiCalls('const m = new Map()\nm.get(k)\nmap.get<number>(1)'), [])
  assert.deepEqual(apiCalls('const x = await get<T>(p)'), [1])
  assert.deepEqual(apiCalls('x = post<T>(p, b)'), [1])
  assert.deepEqual(apiCalls('export async function get<T>(p: string) {}'), [])
  assert.deepEqual(apiCalls("import { get as fetchIt } from '../api'\nawait fetchIt(p)"), [2])
  assert.deepEqual(apiCalls("import { post } from '../api'\nawait post(p, b)"), [2])
  assert.deepEqual(apiCalls('await get(p)'), [1])
  // Prose in a template is not a call.
  assert.deepEqual(apiCalls('<p>Then post <code>/agent</code> commands.</p>'), [])
})

test('matchers: positive tabindex', () => {
  const tpl = (body) => `<template>\n${body}\n</template>`
  assert.deepEqual(positiveTabindex(tpl('<p tabindex="1" />\n<p :tabindex="2" />\n<p tabindex=3 />')), [2, 3, 4])
  assert.deepEqual(positiveTabindex("el.tabIndex = 1\nel.setAttribute('tabindex', '4')\nh({ tabindex: 10 })"), [1, 2, 3])
  assert.deepEqual(positiveTabindex(tpl('<p tabindex="0" />\n<p tabindex="-1" />\n<p :tabindex="open ? 0 : undefined" />')), [])
  assert.deepEqual(positiveTabindex("h.setAttribute('tabindex', '-1')\nel.tabIndex = 0"), [])
})

test('matchers: live regions', () => {
  const tpl = (body) => `<template>\n${body}\n</template>`
  assert.deepEqual(liveRegions(tpl('<p aria-live="polite" />\n<p aria-live="assertive" />\n<p :aria-live="x" />')), [2, 3, 4])
  assert.deepEqual(liveRegions(tpl('<div role="log" aria-live="off" />')), [])
})

// A dot with neither slot text nor a label fails npm test.
test('conventions: silent-dot is enforced', () => {
  assert.equal(RULES.find((r) => r.name === 'silent-dot').enforce, true)
})

test('matchers: silent dots', () => {
  const tpl = (body) => `<template>\n${body}\n</template>`
  assert.deepEqual(silentDots(tpl('<Badge dot />\n<Badge tone="ok" :dot="live" />\n<Badge dot>\n  <span class="x" />\n</Badge>')), [2, 3, 4])
  assert.deepEqual(silentDots(tpl('<Badge dot label="Running" />\n<Badge dot :label="stageLabel(s)" />\n<Badge dot>Failed</Badge>')), [])
  assert.deepEqual(silentDots(tpl('<Badge :dot="a > b">\n  {{ label }}\n</Badge>\n<Badge tone="ok" />\n<Badge title="dot" />')), [])
  assert.deepEqual(silentDots(tpl('<StageBadge dot />\n<Badges dot />')), [])
  assert.deepEqual(silentDots(stripComments(tpl('<!-- <Badge dot /> -->\n<p/>'), 'vue')), [])
})

test('matchers: breakpoints', () => {
  const css = [
    '@media (max-width: 759.98px) {}',
    '@media (min-width: 1180px) {}',
    '@media (max-width: 640px) {}',
    '@media (max-width: 760px) {}',
    '@media (min-width: 759.98px) {}',
    '@media (min-width: 760px) and (max-width: 1179.98px) {}',
    '@media (width < 900px) {}',
    '@media (prefers-reduced-motion: reduce) {}',
  ].join('\n')
  assert.deepEqual(strayBreakpoints(css), [3, 4, 5, 7])
})

test('matchers: raw scrolls', () => {
  const tpl = (body) => `<template>\n${body}\n</template>`
  assert.deepEqual(rawScrolls(tpl('<div class="max-h-60 overflow-y-auto">')), [2])
  assert.deepEqual(rawScrolls(tpl('<div class="overflow-scroll"/>\n<p class="min-[1024px]:overflow-y-auto"/>\n<p class="overflow-auto"/>')), [2, 3, 4])
  assert.deepEqual(rawScrolls(tpl('<div class="overflow-x-auto overflow-hidden overflow-clip overflow-visible">')), [])
  assert.deepEqual(rawScrolls(tpl('<div data-scroll="menu" class="max-h-60 overflow-y-auto">')), [])
  assert.deepEqual(rawScrolls(tpl('<div\n  class="a overflow-y-auto"\n  data-scroll="rail"\n>')), [])
  assert.deepEqual(rawScrolls(tpl('<div data-scroll="nope" class="overflow-y-auto">')), [2])
  assert.deepEqual(rawScrolls('.x { overflow-y: auto }'), [1])
  assert.deepEqual(rawScrolls('.x {\n  overflow: scroll;\n}'), [2])
  assert.deepEqual(rawScrolls('.x { overflow-x: auto; overflow: hidden }'), [])
  assert.deepEqual(rawScrolls("[data-scroll='panel'] { overflow-y: auto }"), [])
  assert.deepEqual(rawScrolls('.a { color: red }\n.b[data-scroll=page] {\n  overflow-y: auto;\n}\n.c { overflow-y: auto }'), [5])
  assert.deepEqual(rawScrolls("<style>\n.x :deep([class*='overflow-y-auto']) { touch-action: pan-y }\n</style>"), [])
  assert.deepEqual(rawScrolls(stripComments('<!-- overflow-y-auto -->\n/* overflow: auto */', 'vue')), [])
})

test('matchers: font sizes', () => {
  assert.deepEqual(rawFontSizes('<p class="text-[11px] text-[0.8rem] text-[1.2em] text-[90%] text-[12] text-[length:var(--s)]">'), [1, 1, 1, 1, 1, 1])
  assert.deepEqual(rawFontSizes('a\n<p class="tablet:text-[11.5px]">\n<p class="hover:text-[13px]">'), [2, 3])
  assert.deepEqual(rawFontSizes('.a { font-size: 12px }\n.b {\n  font-size:1rem\n}'), [1, 3])
  assert.deepEqual(rawFontSizes('<p class="text-[var(--x)] text-(--x) text-[color:var(--x)] text-xs text-meta">'), [])
  assert.deepEqual(rawFontSizes(stripComments('/* font-size: 1px */\n<!-- text-[11px] -->', 'vue')), [])
})

test('matchers: radii', () => {
  assert.deepEqual(rawRadii('.a { border-radius: 4px }\n<p class="rounded-[3px] rounded-t-[2px] rounded-xl rounded-2xl rounded-3xl">'), [1, 2, 2, 2, 2, 2])
  assert.deepEqual(rawRadii('<p class="rounded-xl2">\n<p class="rounded-md rounded-full rounded rounded-lg">\n<p class="x-rounded-xl">'), [])
  assert.deepEqual(rawRadii('a\n<p class="tablet:rounded-xl">'), [2])
  assert.deepEqual(rawRadii(stripComments('/* border-radius: 1px */', 'vue')), [])
})

test('matchers: shadows', () => {
  assert.deepEqual(rawShadows('.a { box-shadow: 0 0 1px red }\n<p class="shadow-sm shadow-md shadow-lg shadow-xl shadow-2xl shadow-[0_0_1px]">'), [1, 2, 2, 2, 2, 2, 2])
  assert.deepEqual(rawShadows('<p class="shadow-none shadow-xs shadow-md2">\n.a { box-shadow: var(--shadow) }'), [2])
  assert.deepEqual(rawShadows('--shadow: none;\nbox: var(--shadow);\n<UCard :ui="{ shadow: 1 }" shadow />'), [])
  assert.deepEqual(rawShadows(stripComments('/* box-shadow: x */', 'vue')), [])
})

test('matchers: uppercase', () => {
  assert.deepEqual(uppercaseUses('<p class="uppercase tracking-wide">\n.a { text-transform: uppercase }'), [1, 2])
  assert.deepEqual(uppercaseUses('s.toUpperCase()\nconst uppercased = 1\nnot-uppercase\nUPPERCASE'), [])
  assert.deepEqual(uppercaseUses(stripComments('/* uppercase */\n<!-- uppercase -->', 'vue')), [])
})
