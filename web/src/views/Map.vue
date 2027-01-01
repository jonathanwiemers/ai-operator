<script setup lang="ts">
// /map: everything that runs, on one map one zooms into
// (docs/specs/desk-live-map.spec.md). The address names the card in view
// (?at=<id>), or the list (?view=list). What needs the owner and the people who
// read a message are in the panel beside it (MapPanel). With page=1 the page of the card
// lies over the map (MapPage).
import UBreadcrumb from '@nuxt/ui/components/Breadcrumb.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import UPageHeader from '@nuxt/ui/components/PageHeader.vue'
import UTooltip from '@nuxt/ui/components/Tooltip.vue'
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { isNavigationFailure, NavigationFailureType, useRoute, useRouter } from 'vue-router'
import Badge from '../components/Badge.vue'
import { connectError } from '../connectGitLab'
import type { MapCard } from '../generated/views'
import { useNow } from '../live'
import { fold as foldCards, isLarge, withJobs } from '../map/atWork'
import { connections, describe, pageOf, shortName, stateName } from '../map/describe'
import { rem, stateLook } from '../map/face'
import MapControls from '../map/MapControls.vue'
import MapList from '../map/MapList.vue'
import MapSeal from '../map/MapSeal.vue'
import { getPlan } from '../client'
import { useCreated } from '../map/created'
import { withoutKept } from '../map/kept'
import { nearest, needing } from '../map/mapStore'
import { pageAt, pageFor } from '../map/pages'
import { newPanelState, type Focus, type Opened } from '../map/panelState'
import { bandOf, emptyLayout, holdsCards, lowest, memoryFrom, place, type Held, type Memory } from '../map/places'
import { useMap } from '../map/useMap'
import { textEntry } from '../textEntry'
import MapCanvas from '../ui/MapCanvas.vue'
import { sheetOpen, useBackClose } from '../ui/useBackClose'

// pageFailed: it did not load, as after an update of the Desk.
const pageFailed = ref(false)
const loadPage = async () => {
  try {
    const page = await import('../map/MapPage.vue')
    pageFailed.value = false
    return page
  } catch (e) {
    pageFailed.value = true
    throw e
  }
}
const MapPage = defineAsyncComponent(loadPage)
const MapPanel = defineAsyncComponent(() => import('../map/MapPanel.vue'))
const MapPanelBody = defineAsyncComponent(() => import('../map/MapPanelBody.vue'))
const MapFind = defineAsyncComponent(() => import('../map/MapFind.vue'))

const route = useRoute()
const router = useRouter()
const now = useNow()
const { map: sent, connected } = useMap()
const map = computed(() => {
  const all = sent.value && withJobs(sent.value)
  return all && { ...all, cards: withoutKept(all.cards) }
})
const cards = computed(() => map.value?.cards ?? [])
// folded is what is drawn: an issue at work with all that works on it in one card. The
// panel and the pages have all cards.
const folded = computed(() => foldCards(map.value ?? { cards: [], links: [] }))
const list = computed(() => route.query.view === 'list')
const byId = computed(() => new Map(cards.value.map((c) => [c.id, c])))
const pageOn = (c: MapCard) => pageFor(c, (id) => byId.value.get(id), map.value?.links ?? [])
// asked is the card in the address. One of an agent, a merge request or a pipeline that
// its issue took in leads to the issue, and the address then changes to it.
const named = computed(() => (typeof route.query.at === 'string' ? route.query.at : null))
// writes: one writes in the panel. lead is the milestone that a draft became, asking while
// the plan is asked for it.
const writes = ref(false)
const { lead, asking } = useCreated(() => named.value, () => (map.value ? byId.value : null), () => writes.value, getPlan)
const asked = computed(() => named.value && folded.value.leadsTo(lead(named.value)))

// paged is the card whose page lies over the map. One that goes keeps its page
// until one leaves it.
const wanted = computed(() => (route.query.page === '1' ? asked.value : null))
const known = computed(() => {
  const c = byId.value.get(wanted.value ?? '')
  return c && pageOn(c) === c.id ? c : null
})
const last = shallowRef<MapCard | null>(null)
watch(known, (c) => c && (last.value = c), { immediate: true, flush: 'sync' })
const paged = computed(() => known.value ?? (wanted.value && last.value?.id === wanted.value ? last.value : null))
// mapAsked is the card the map behind it is on, and size what the map keeps then.
const mapAsked = ref(asked.value)
watch([asked, wanted], ([id, over]) => over || (mapAsked.value = id), { flush: 'sync' })
const size = shallowRef({ w: 0, h: 0 })
// The list is as high as its rows, and the window scrolls it on a phone.
const measure = () => page.value && (size.value = { w: page.value.clientWidth, h: list.value ? Math.min(page.value.clientHeight, window.innerHeight) : page.value.clientHeight })
watch(() => !!paged.value, (v) => v && measure(), { flush: 'sync' })

// The places are kept in this browser, apart for a window that is higher than
// wide and one that is wider than high.
const phone = window.matchMedia('(max-width: 759.98px)')
const isPhone = ref(phone.matches)
const onWidth = () => (isPhone.value = phone.matches)
const page = useTemplateRef<HTMLElement>('page')
let tall = false
let memory: Memory | null = null
// guessed: the columns were chosen while the list showed. low is the height of
// the lowest rows in the layout.
let guessed = false
let low = 0
const key = () => `desk-map-${tall ? 'tall' : 'wide'}`
function kept(): Memory {
  try {
    return memoryFrom(localStorage.getItem(key()))
  } catch {
    // Storage is blocked: a new layout.
    return memoryFrom(null)
  }
}
// room is the free part of the map's window, without the edges and the bar on
// top (see covered). The list has a page of its own: there it is a guess.
function room() {
  const el = list.value ? null : paged.value ? size.value : { w: page.value?.clientWidth, h: page.value?.clientHeight }
  const [w, h] = [(el?.w || window.innerWidth) - 32, Math.max(1, (el?.h || window.innerHeight) - 88)]
  return { w, aspect: w / h }
}
const layout = shallowRef(emptyLayout())
// lay gives every card its place. held is the milestone whose places stay, see
// below.
function lay(held: Held | null = null) {
  if (!map.value) return
  const { w, aspect } = room()
  const free = w - (column.value ? columnWidth : 0)
  if (aspect < 1 !== tall) {
    tall = aspect < 1
    memory = null
  }
  // The columns are chosen for the window as it is now, and then stay: the bars
  // of a phone come and go.
  const opening = !memory
  if (opening) guessed = list.value
  memory ??= kept()
  low = lowest(free, tall)
  layout.value = place(folded.value.cards, folded.value.links, memory, aspect, opening, held, free, { page: w, open: unfolded })
  try {
    localStorage.setItem(key(), JSON.stringify(memory))
  } catch {
    // The places then last as long as the page.
  }
  if (opening) placeFor(asked.value)
}
// unfolded are the milestones whose merged issues are unfolded.
const unfolded = new Set<string>()
function fold(id: string) {
  if (!unfolded.delete(id)) unfolded.add(id)
  lay(heldNow())
}
// placeFor gives a card one asks for its place: it may be new in the milestone in
// view, or folded with the merged issues.
function placeFor(id: string | null) {
  const { parent } = byId.value.get(id ?? '') ?? {}
  if (!id || !parent || layout.value.placed.has(id)) return
  lay()
  if (layout.value.placed.has(id) || !layout.value.stands.get(parent)?.fold || unfolded.has(parent)) return
  unfolded.add(parent)
  lay()
}
const canvas = useTemplateRef<InstanceType<typeof MapCanvas>>('canvas')
// While a card in a milestone is in view, or one writes beside the milestone,
// all places in it stay; the new ones come after that.
const held = computed(() => {
  const p = layout.value.placed.get(canvas.value?.looking() ?? '')
  return p?.inside ?? (p && writes.value && holdsCards(p.card) ? p.card.id : null)
})
const heldNow = () => (held.value ? { id: held.value, was: layout.value } : null)
watch([map, held], () => lay(heldNow()))
watch(isPhone, () => lay())
function onSize() {
  if (list.value || paged.value) return
  const { w, aspect } = room()
  if (guessed) memory = null
  if (guessed || aspect < 1 !== tall) lay()
  else fitRows(w)
}
// The panel's column takes free width: the rows of a milestone may have to be
// higher then, so that one can hit them. Nothing else is laid out for it: whether two
// large cards stand side by side follows from the whole page.
// It has the same width at every text size.
const columnWidth = 400
const fitRows = (w = room().w) => map.value && !list.value && (bandOf(w) !== layout.value.band || lowest(w - (column.value ? columnWidth : 0), tall) !== low) && lay(heldNow())
let watcher: ResizeObserver | undefined

// at is the card in view; an address of a card that is gone, or has no place of its
// own as a requirement, leads to the closest one around it.
const onMap = computed(() => (mapAsked.value ? nearest(mapAsked.value, (x) => layout.value.placed.has(x)) : null))
const at = computed(() => paged.value?.id ?? onMap.value)
const card = computed(() => (onMap.value ? (layout.value.placed.get(onMap.value)?.card ?? null) : null))
const text = computed(() => card.value && describe(card.value, now.value))
// cardPage is where the button on a phone leads: to its page here, else in the Desk.
const cardPage = computed(() => {
  const over = card.value && pageOn(card.value)
  if (over) return { to: pageAt(over), label: 'Open', 'aria-label': `Open ${card.value!.title}` }
  const to = card.value && pageOf(card.value)
  return to ? { to, label: 'Open page' } : null
})
const near = computed(() => (card.value ? connections(card.value.id, folded.value.links, (id) => byId.value.get(id)).flatMap((c) => c.cards).slice(0, 4) : []))
const query = (id: string | null) => ({ view: list.value ? 'list' : undefined, at: id ?? undefined, page: id && id === wanted.value ? '1' : undefined })
const open = (id: string | null) => void (id !== asked.value && router.push({ query: query(id) }))
// One who asks for a card that has no place yet leaves the milestone in view.
watch(asked, placeFor)

// Zooming changes the address without a new entry for Back. It waits while a
// sheet is open, which any navigation closes, while another navigation is
// on its way, which it would end, and while nobody knows yet where the address leads.
const behind = ref(false)
const going = ref(false)
const free = computed(() => !sheetOpen.value && !going.value && !asking.value)
let soon: number | undefined
// A new address costs a frame, so it waits until the zoom rests a little.
function look() {
  void loadPage().catch(() => {})
  behind.value = true
  window.clearTimeout(soon)
  soon = window.setTimeout(catchUp, 80)
}
function catchUp() {
  if (!behind.value || !free.value || wanted.value) return
  behind.value = false
  if (!canvas.value) return
  const id = canvas.value.looking()
  if (id !== asked.value) void router.replace({ query: query(id) })
}
watch(free, (v) => {
  window.clearTimeout(soon)
  if (v) soon = window.setTimeout(catchUp, 50)
})
const stops = [
  router.beforeEach(() => {
    going.value = true
  }),
  router.afterEach((to, _from, failure) => {
    // A newer navigation ended this one, and is still on its way.
    if (isNavigationFailure(failure, NavigationFailureType.cancelled)) return
    going.value = false
    if (opening.value && (to.query.at ?? null) !== opening.value.id) opening.value = null
  }),
  router.onError(() => {
    going.value = false
  }),
]

const trail = computed(() => {
  const out: { label: string; to?: object; active?: boolean }[] = []
  for (let c: MapCard | null = paged.value ?? card.value; c; c = byId.value.get(c.parent ?? '') ?? null) {
    const t = describe(c, now.value)
    out.unshift({ label: t.ref && t.kind !== 'Milestone' ? `${t.ref} ${c.title}` : c.title, to: paged.value && pageOn(c) ? pageAt(c.id, 'page', route.query.view) : { query: { view: route.query.view, at: c.id } } })
  }
  const last = out.at(-1)
  if (last) out[out.length - 1] = { label: last.label, active: true }
  return out
})

// N need you: each click goes to the next one. An issue also stands for what it took in.
const waiting = computed(() => {
  const order = [...layout.value.placed.keys()]
  const counts = new Map<string, number>()
  for (const c of needing(cards.value)) counts.set(folded.value.leadsTo(c.id), (counts.get(folded.value.leadsTo(c.id)) ?? 0) + c.needs!.length)
  return [...counts].map(([id, n]) => ({ id, n })).sort((a, b) => order.indexOf(a.id) - order.indexOf(b.id))
})
const needsCount = computed(() => waiting.value.reduce((n, c) => n + c.n, 0))
function nextNeed(from: string | null, focus: Focus) {
  const i = waiting.value.findIndex((c) => c.id === from)
  const next = waiting.value[(i + 1) % waiting.value.length]
  if (next) act(next.id, focus)
}
const others = (id: string | null) => waiting.value.reduce((n, c) => n + (c.id === id ? 0 : c.n), 0)

// The panel: a column beside the map from 1180 px, else a sheet over it.
const wide = window.matchMedia('(min-width: 1180px)')
const isWide = ref(wide.matches)
const onWide = () => (isWide.value = wide.matches)
const panel = ref(false)
const panelUsed = ref(false)
const opened = shallowRef<Opened>({ id: null, focus: '' })
// state outlives the panel's body; inPanel is the card it shows.
const state = newPanelState()
const inPanel = state.shown
const column = computed(() => panel.value && isWide.value)
watch(column, () => fitRows())
const sheet = computed({
  get: () => panel.value && !isWide.value,
  set: (v) => {
    if (!isWide.value) panel.value = v
  },
})
useBackClose(sheet, { keepOnQuery: true })

// act opens the panel on a card, once the address names it: the sheet's own
// entry for Back comes on top of that.
const opening = shallowRef<Opened | null>(null)
function act(card: string | null, focus: Focus, need?: string) {
  const id = card && folded.value.leadsTo(card)
  opening.value = { id, focus: focus || (isWide.value ? '' : 'panel'), need }
  goTo(id)
}
watch([opening, asked, going], ([o]) => {
  if (!o || going.value || o.id !== asked.value) return
  opening.value = null
  opened.value = o
  panel.value = panelUsed.value = true
})
// goTo leads to a card. Rows of the list are no places, and the sheet has its
// own entry, so there the address changes without a new one.
function goTo(id: string | null) {
  // Its page is there already.
  if ((id === null && asked.value === null) || (id && id === paged.value?.id)) return
  if (list.value || sheet.value) return void (id !== asked.value && router.replace({ query: query(id) }))
  // One new in the milestone in view has no place yet.
  if (!paged.value && canvas.value && (!id || layout.value.placed.has(id))) canvas.value.go(id)
  else open(id)
}
// talk: the key T and the button Talk. The panel keeps what it shows.
function talk(id = at.value) {
  if (!map.value) return
  if (panel.value) opened.value = { id: state.opened ? inPanel.value : opened.value.id, focus: 'box' }
  else act(id, 'box')
}
// coming is a plan one has just started in the panel: the camera goes to its card once
// that is there, unless one went on to something else.
const coming = ref<string | null>(null)
watch([coming, byId], ([id]) => {
  if (!id || !byId.value.has(id)) return
  coming.value = null
  if (panel.value) act(id, 'panel')
  else goTo(id)
}, { flush: 'post' })
watch(asked, () => (coming.value = null))
function closed() {
  // The sheet also goes when the window gets wide enough for the column.
  if (panel.value) return
  failure.value = ''
  const id = CSS.escape(inPanel.value ?? '')
  const from = paged.value ? page.value?.querySelector('[data-map-page]') : page.value
  const to = from?.querySelector<HTMLElement>(list.value ? `[data-map-row="${id}"] [data-map-row-talk]` : `[data-map-card="${id}"] [data-map-link]`)
  ;(to ?? from?.querySelector<HTMLElement>('[data-map-talk-button]'))?.focus({ preventScroll: !list.value })
}
watch(column, (v) => {
  if (!v && !panel.value) void nextTick(closed)
})

// Connecting GitLab leaves the page and comes back to the card with talk=1, or
// with why it failed (gitlab_error).
const failure = ref(typeof route.query.gitlab_error === 'string' ? connectError(route.query.gitlab_error) : '')
const back = (id: string | null) => router.resolve({ query: { ...query(id), talk: '1' } }).fullPath
if (route.query.talk || failure.value) {
  const stop = watch(
    map,
    async (m) => {
      if (!m) return
      await nextTick()
      stop()
      await router.replace({ query: query(asked.value) })
      act(at.value, 'box')
    },
    { immediate: true },
  )
}

// enter opens the page of a card on the map. The address names the card first, so
// that one comes back to it.
async function enter(id: string) {
  const c = byId.value.get(id)
  const to = c && pageOn(c)
  if (!to) return
  window.clearTimeout(soon)
  behind.value = false
  if (id !== asked.value) await router.replace({ query: query(id) })
  await router.push(pageAt(to))
}
// from is where the page was opened: on the map or its list, on another page, or
// nowhere here (a link).
const from = ref<unknown>()
const readFrom = () => void (from.value = (history.state as { mapPage?: unknown } | null)?.mapPage)
readFrom()
stops.push(router.afterEach(readFrom))
const finding = ref(false)
// A new query would close Find with what one typed, as any sheet but the panel's. So the
// address waits until it is closed.
const closes = computed(() => finding.value || (sheetOpen.value && !sheet.value))
watch(
  [named, asked, going, closes],
  () => {
    if (going.value || closes.value || named.value === asked.value) return
    void router.replace({ query: { ...route.query, at: asked.value ?? undefined }, state: from.value === undefined ? undefined : { mapPage: from.value as string } })
  },
  { immediate: true },
)
// leave goes back by one page, toMap to the map or its list at once.
const toMap = () => ({ query: { view: route.query.view, at: mapAsked.value ?? undefined } })
const leave = () => void (from.value ? router.back() : router.replace(toMap()))
// An address of a card without a page of its own leads to the one it has, and one
// of a card that is gone to the map.
watch(
  [wanted, map],
  () => {
    if (!map.value || !wanted.value || paged.value) return
    const near = nearest(wanted.value, (x) => byId.value.has(x))
    const to = near === wanted.value ? pageOn(byId.value.get(near)!) : null
    void router.replace({ query: { view: route.query.view, at: to ?? near ?? undefined, page: to ? '1' : undefined } })
  },
  { immediate: true },
)

// The page grows out of its card, and goes back into it. The Desk's page scrolls
// it, on a phone the window.
const scroller = () => (isPhone.value ? document.scrollingElement : page.value?.closest('[data-scroll=page]')) ?? null
const calm = window.matchMedia('(prefers-reduced-motion: reduce)')
// scrolls are how far down one read each page, scrolled the last one of them.
const scrolls = new Map<string, number>()
let scrolled = 0
// ready: the page is drawn. Back leads to where one was on it, and it takes the
// focus unless one is in the panel or came by a link.
let top = 0
let takes = false
function ready() {
  scroller()?.scrollTo({ top, behavior: 'instant' })
  if (takes) page.value?.querySelector<HTMLElement>('[data-map-page]')?.focus({ preventScroll: true })
}
function clips(el: Element) {
  const r = calm.matches || list.value ? null : page.value?.querySelector(`[data-map-card="${CSS.escape(onMap.value ?? '')}"]`)?.getBoundingClientRect()
  if (!r) return null
  const [a, top] = [el.getBoundingClientRect(), page.value!.getBoundingClientRect().top]
  const bottom = Math.min(window.innerHeight, top + size.value.h)
  const inset = (...at: number[]) => `inset(${at.map((v) => `${Math.max(0, v).toFixed(1)}px`).join(' ')} round 10px)`
  return { card: inset(Math.max(r.top, top) - a.top, a.right - r.right, a.bottom - Math.min(bottom, r.bottom), r.left - a.left), all: inset(top - a.top, 0, a.bottom - bottom, 0) }
}
function onEnter(el: Element, done: () => void) {
  const at = from.value ? clips(el) : null
  if (!at) return done()
  el.animate([{ clipPath: at.card }, { clipPath: at.all }], { duration: 420, easing: 'cubic-bezier(0.2, 0.8, 0.2, 1)' }).finished.then(done, done)
}
function onLeave(el: Element, done: () => void) {
  // Out of the flow, where it was.
  Object.assign((el as HTMLElement).style, { position: 'absolute', insetInline: '0', top: `${-scrolled}px`, pointerEvents: 'none' })
  const at = clips(el)
  if (!at) return done()
  el.animate([{ clipPath: at.all }, { clipPath: at.card, opacity: 0.2 }], { duration: 260, easing: 'cubic-bezier(0.4, 0, 0.6, 1)' }).finished.then(done, done)
}
watch(
  () => paged.value?.id,
  async (id, was) => {
    // The page one leaves is still there.
    scrolled = scroller()?.scrollTop ?? 0
    scrolls.set(was ?? '', scrolled)
    const active = document.activeElement
    takes = !active || active === document.body || (!!page.value?.contains(active) && !active.closest('[data-map-panel]'))
    top = (history.state as { forward?: unknown } | null)?.forward ? (scrolls.get(id ?? '') ?? 0) : 0
    if (id) return void (takes &&= !!from.value)
    await nextTick()
    scroller()?.scrollTo({ top, behavior: 'instant' })
    // The card has gone meanwhile: on to the one around it.
    if (onMap.value !== mapAsked.value) void router.replace({ query: query(onMap.value) })
    else if (canvas.value) look()
    if (!takes) return
    // The map can take the focus once it is not inert.
    await nextTick()
    // The panel opened meanwhile and has it.
    if (document.activeElement?.closest('[data-map-panel]')) return
    if (list.value) page.value?.querySelector<HTMLElement>(`[data-map-row="${CSS.escape(was ?? '')}"] [data-map-row-open]`)?.focus({ preventScroll: true })
    else if (onMap.value) canvas.value?.focusOn(onMap.value)
  },
)

const reload = () => window.location.reload()

const findUsed = ref(false)
watch(finding, (v) => (findUsed.value ||= v))
useBackClose(finding)
function onKey(e: KeyboardEvent) {
  const on = e.target as Element | null
  if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || textEntry(e.target) || on?.closest?.('[role=dialog],[role=menu],[role=listbox]')) return
  if (e.key === '/') finding.value = true
  else if (e.key === 't' || e.key === 'T') talk((list.value && on?.closest?.<HTMLElement>('[data-map-row]')?.dataset.mapRow) || at.value)
  else if (e.key === 'Escape' && paged.value) leave()
  else return
  e.preventDefault()
}
// Escape closes the panel first, wherever the focus is; the next one goes out
// (MapCanvas). An open menu of the text box and an input method take their own.
function onEscape(e: KeyboardEvent) {
  const inside = '[role=dialog],[role=menu],[role=listbox],[role=combobox][aria-expanded=true]'
  if (e.key !== 'Escape' || e.isComposing || !panel.value || (e.target as Element | null)?.closest?.(inside)) return
  e.preventDefault()
  panel.value = false
}
onMounted(() => {
  try {
    // The first version of the map kept its places on a phone there.
    localStorage.removeItem('desk-map-phone')
  } catch {
    // Storage is blocked: there is nothing.
  }
  watcher = new ResizeObserver(onSize)
  watcher.observe(page.value!)
  if (paged.value) measure()
  phone.addEventListener('change', onWidth)
  wide.addEventListener('change', onWide)
  window.addEventListener('keydown', onKey)
  window.addEventListener('keydown', onEscape, true)
})
onBeforeUnmount(() => {
  for (const stop of stops) stop()
  window.clearTimeout(soon)
  watcher?.disconnect()
  phone.removeEventListener('change', onWidth)
  wide.removeEventListener('change', onWide)
  window.removeEventListener('keydown', onKey)
  window.removeEventListener('keydown', onEscape, true)
})

// slim: the card itself says what the sheet would repeat, or the window is
// low. Only its links are left.
const slim = computed(() => !!card.value && (['milestone', 'queue', 'plan', 'draft'].includes(card.value.kind) || isLarge(card.value) || !layout.value.tall))
// The bar on top is as high as its text needs.
const covered = computed(() => ({
  top: 4.5 * rem(),
  right: column.value ? columnWidth + 16 : 16,
  bottom: isPhone.value && card.value ? (slim.value ? 76 : 196) : 16,
  most: isPhone.value ? (layout.value.tall ? 196 : 76) : 16,
}))
const controls = computed(() => ({ map: map.value, connected: connected.value, now: now.value, needs: needsCount.value, panel: panel.value }))
const pill = 'pointer-events-auto flex h-11 items-center rounded-lg border border-(--border-strong) bg-(--surface)'
// On the map the header floats over the cards. The page's name gives way to its
// buttons where both do not fit.
const headerUi = computed(() => ({
  root: ['@container border-0 py-0', list.value ? 'mb-3' : 'pointer-events-none absolute top-3 left-3 z-20', list.value ? '' : column.value ? 'right-[412px]' : 'right-3'],
  wrapper: 'flex-row flex-nowrap items-center justify-start gap-2',
  title: [pill, 'shrink-0 px-3 text-base font-semibold text-(--text) @max-[21rem]:sr-only'],
  links: 'flex min-w-0 flex-1 flex-nowrap items-center gap-2',
}))
</script>

<template>
  <div ref="page" class="relative" :class="paged ? 'block flex-none!' : list ? ['page', column && 'pe-[416px]!'] : 'flex overflow-clip max-tablet:h-[calc(100dvh-57px-var(--bottombar)-env(safe-area-inset-top)-env(safe-area-inset-bottom))]'" data-map>
    <!-- The map stays behind a page, as it was, and is not seen once the page has
         grown over it; the list goes meanwhile. -->
    <div v-if="!list || !paged" :class="list ? 'contents' : paged ? 'invisible absolute top-0 left-0 flex overflow-clip transition-[visibility] duration-0 delay-420' : 'relative flex min-w-0 flex-1'" :style="paged ? { width: `${size.w}px`, height: `${size.h}px` } : undefined" :inert="!!paged">
      <UPageHeader title="Map" :ui="headerUi">
        <template #links>
          <div v-if="trail.length && !list && !column" :class="pill" class="min-w-0 overflow-hidden px-3 max-desktop:hidden" data-map-trail>
            <UBreadcrumb :items="trail" aria-label="Card in view" :ui="{ list: 'min-w-0 gap-1', link: 'text-meta', linkLabel: 'max-w-[24ch] truncate', separatorIcon: 'size-4' }" />
          </div>
          <MapControls v-bind="controls" @need="(keys) => nextNeed(at, keys ? 'panel' : '')" @talk="talk()" @find="finding = true">
            <UTooltip v-if="list" text="Show the map">
              <UButton color="neutral" variant="ghost" icon="i-lucide-waypoints" aria-label="Show the map" class="max-tablet:min-h-11 max-tablet:min-w-11 max-tablet:justify-center" :to="{ query: { at: asked ?? undefined } }" />
            </UTooltip>
            <template v-else>
              <UTooltip text="Show as a list">
                <UButton color="neutral" variant="ghost" icon="i-lucide-list-tree" aria-label="Show as a list" class="max-tablet:min-h-11 max-tablet:min-w-11 max-tablet:justify-center" :to="{ query: { view: 'list', at: asked ?? undefined } }" />
              </UTooltip>
              <UTooltip text="Whole map (0)">
                <UButton color="neutral" variant="ghost" icon="i-lucide-maximize" aria-label="Whole map" @click="canvas?.go(null)" />
              </UTooltip>
            </template>
          </MapControls>
        </template>
      </UPageHeader>

      <template v-if="list">
        <MapList v-if="cards.length" :cards="folded.cards" :parts="folded.parts" :now="now" @act="(id, keys) => act(id, keys ? 'panel' : '')" />
        <UEmpty v-else-if="map" title="No projects" description="The map shows a project as soon as you may see one." />
      </template>
      <template v-else>
        <MapCanvas ref="canvas" class="min-h-0 flex-1" :layout="layout" :links="folded.links" :parts="folded.parts" :now="now" :asked="mapAsked" :at="onMap" :covered="covered" :still="writes || !!paged" :off="!!paged" @look="look" @open="open" @act="act" @enter="enter" @fold="fold" />
        <!-- On a phone no part of a card shows between the controls. -->
        <div class="pointer-events-none absolute inset-x-0 top-0 z-10 h-16 bg-(--map-ground) tablet:hidden" aria-hidden="true" />
        <UEmpty v-if="map && !cards.length" class="absolute inset-0 m-auto h-fit" title="No projects" description="The map shows a project as soon as you may see one." />
        <!-- On a phone a card never gets big enough to name the cards around it. -->
        <section v-if="isPhone && card && text" class="absolute inset-x-0 bottom-0 z-20 overflow-hidden rounded-t-lg border-t border-(--border-strong) bg-(--surface) px-4" :class="slim ? 'flex h-15 items-center gap-2' : 'grid h-45 grid-cols-1 content-start gap-1 py-3'" aria-label="Card in view" data-map-sheet>
          <div v-if="!slim" class="flex items-center gap-2 text-meta text-(--text-2)">
            <Badge :tone="text.tone === 'muted' ? 'neutral' : text.tone">{{ text.word }}</Badge>
            <span class="truncate">{{ text.kind }} {{ text.ref }}</span>
            <UButton v-if="cardPage" class="ms-auto min-h-11" size="sm" color="neutral" variant="outline" v-bind="cardPage" />
          </div>
          <span v-if="!slim" class="line-clamp-2 text-map-title font-medium [overflow-wrap:anywhere]">{{ text.title }}</span>
          <span v-if="!slim" class="line-clamp-1 text-map text-(--text-2)">{{ text.line }}</span>
          <nav v-if="near.length" class="flex min-w-0 flex-1 gap-2 overflow-hidden" aria-label="Connected cards">
            <UButton v-for="c in slim ? near.slice(0, 3) : near" :key="c.id" class="min-h-11 min-w-0 flex-1" size="sm" color="neutral" variant="soft" :to="{ query: { at: c.id } }" :label="shortName(c, describe(c, now))" :aria-label="stateName(shortName(c, describe(c, now)), describe(c, now))" :ui="{ label: 'truncate' }"><template #leading><MapSeal :kind="c.kind" :mark="describe(c, now).mark" class="h-4" /></template></UButton>
          </nav>
          <UButton v-if="slim && cardPage" class="ms-auto min-h-11 shrink-0" size="sm" color="neutral" variant="outline" v-bind="cardPage" />
        </section>
      </template>
    </div>
    <Transition :css="false" @enter="onEnter" @leave="onLeave">
      <div v-if="paged" class="relative z-20 bg-(--paper)" :class="[stateLook[describe(paged, now).mark], column && 'pe-[400px]']" :style="{ minHeight: `${size.h}px` }">
        <UEmpty v-if="pageFailed" role="alert" class="min-h-dvh" title="The page did not load" description="The Desk may have been updated. Reload to try again." :actions="[{ label: 'Reload', onClick: reload }, { label: from === 'page' ? 'Back' : list ? 'Back to the list' : 'Back to the map', color: 'neutral', variant: 'outline', onClick: leave }]" />
        <MapPage v-else :key="paged.id" :card="paged" :cards="cards" :links="map?.links ?? []" :now="now" :trail="column ? [] : trail" :home="from !== 'page'" :list="list" :gone="!known" @ready="ready" @back="leave" @map="router.push(toMap())" @act="act">
          <template #controls>
            <MapControls v-bind="controls" @need="(keys) => nextNeed(at, keys ? 'panel' : '')" @talk="talk()" @find="finding = true" />
          </template>
        </MapPage>
      </div>
    </Transition>
    <MapPanel v-if="panelUsed" :open="panel" :sheet="!isWide" @close="panel = false" @closed="closed">
      <MapPanelBody
        :cards="cards"
        :links="map?.links ?? []"
        :now="now"
        :view="at"
        :opened="opened"
        :state="state"
        :others="others"
        :back="back"
        :connect-failure="failure"
        @close="panel = false"
        @next="(id) => nextNeed(id, 'panel')"
        @go="(id) => act(id, 'panel')"
        @held="(v) => (writes = v)"
        @coming="(id) => (coming = id)"
      />
    </MapPanel>
    <MapFind v-if="findUsed" v-model:open="finding" :cards="folded.cards" :parts="folded.parts" :now="now" :fullscreen="isPhone" />
  </div>
</template>
