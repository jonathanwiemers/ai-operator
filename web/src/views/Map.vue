<script setup lang="ts">
// /map: everything that runs, on one map one zooms into
// (docs/specs/desk-live-map.spec.md). The address names the card in view
// (?at=<id>), or the list (?view=list). It shows and links; one acts on the
// pages behind the cards.
import UBreadcrumb from '@nuxt/ui/components/Breadcrumb.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import UPageHeader from '@nuxt/ui/components/PageHeader.vue'
import UTooltip from '@nuxt/ui/components/Tooltip.vue'
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { isNavigationFailure, NavigationFailureType, useRoute, useRouter } from 'vue-router'
import Badge from '../components/Badge.vue'
import { useNow } from '../live'
import { connections, describe, pageOf } from '../map/describe'
import { rem } from '../map/face'
import MapHealth from '../map/MapHealth.vue'
import MapList from '../map/MapList.vue'
import { nearest, needing } from '../map/mapStore'
import { emptyLayout, lowest, memoryFrom, place, type Held, type Memory } from '../map/places'
import { useMap } from '../map/useMap'
import { textEntry } from '../textEntry'
import MapCanvas from '../ui/MapCanvas.vue'
import { sheetOpen, useBackClose } from '../ui/useBackClose'

const MapFind = defineAsyncComponent(() => import('../map/MapFind.vue'))

const route = useRoute()
const router = useRouter()
const now = useNow()
const { map, connected } = useMap()
const cards = computed(() => map.value?.cards ?? [])
const list = computed(() => route.query.view === 'list')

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
  const el = list.value ? null : page.value
  const [w, h] = [(el?.clientWidth || window.innerWidth) - 32, Math.max(1, (el?.clientHeight || window.innerHeight) - 88)]
  return { w, aspect: w / h }
}
const layout = shallowRef(emptyLayout())
// lay gives every card its place. held is the milestone whose places stay, see
// below.
function lay(held: Held | null = null) {
  if (!map.value) return
  const { w, aspect } = room()
  if (aspect < 1 !== tall) {
    tall = aspect < 1
    memory = null
  }
  // The columns are chosen for the window as it is now, and then stay: the bars
  // of a phone come and go.
  const opening = !memory
  if (opening) guessed = list.value
  memory ??= kept()
  low = lowest(w, tall)
  layout.value = place(cards.value, map.value.links, memory, aspect, opening, held, w)
  try {
    localStorage.setItem(key(), JSON.stringify(memory))
  } catch {
    // The places then last as long as the page.
  }
}
const canvas = useTemplateRef<InstanceType<typeof MapCanvas>>('canvas')
// While a card in a milestone is in view, all places in that milestone stay;
// the new ones come when the reader leaves it.
const held = computed(() => {
  const id = canvas.value?.looking()
  return (id && layout.value.placed.get(id)?.inside) || null
})
const heldNow = () => (held.value ? { id: held.value, was: layout.value } : null)
watch([map, held], () => lay(heldNow()))
watch(isPhone, () => lay())
function onSize() {
  if (list.value) return
  const { w, aspect } = room()
  if (guessed) memory = null
  if (guessed || aspect < 1 !== tall) lay()
  else if (lowest(w, tall) !== low) lay(heldNow())
}
let watcher: ResizeObserver | undefined

// at is the card in view; an address of a card that is gone leads to the
// closest one around it.
const asked = computed(() => (typeof route.query.at === 'string' ? route.query.at : null))
const at = computed(() => (asked.value ? nearest(asked.value, (x) => layout.value.placed.has(x)) : null))
const card = computed(() => (at.value ? (layout.value.placed.get(at.value)?.card ?? null) : null))
const text = computed(() => card.value && describe(card.value, now.value))
const cardPage = computed(() => card.value && pageOf(card.value))
const near = computed(() => (card.value ? connections(card.value.id, map.value?.links ?? [], (id) => layout.value.placed.get(id)?.card).flatMap((c) => c.cards).slice(0, 4) : []))
const query = (id: string | null) => ({ at: id ?? undefined })
const open = (id: string | null) => void (id !== asked.value && router.push({ query: query(id) }))
// One who asks for a card that has no place yet leaves the milestone in view.
watch(asked, (id) => {
  if (id && !layout.value.placed.has(id) && cards.value.some((c) => c.id === id)) lay()
})

// Zooming changes the address without a new entry for Back. It waits while a
// sheet is open, which any navigation closes, and while another navigation is
// on its way, which it would end.
const behind = ref(false)
const going = ref(false)
const free = computed(() => !sheetOpen.value && !going.value)
let soon: number | undefined
// A new address costs a frame, so it waits until the zoom rests a little.
function look() {
  behind.value = true
  window.clearTimeout(soon)
  soon = window.setTimeout(catchUp, 80)
}
function catchUp() {
  if (!behind.value || !free.value) return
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
  router.afterEach((_to, _from, failure) => {
    // A newer navigation ended this one, and is still on its way.
    if (!isNavigationFailure(failure, NavigationFailureType.cancelled)) going.value = false
  }),
  router.onError(() => {
    going.value = false
  }),
]

const trail = computed(() => {
  const out: { label: string; to?: { query: { at?: string } }; active?: boolean }[] = []
  for (let c = card.value; c; c = c.parent ? (layout.value.placed.get(c.parent)?.card ?? null) : null) {
    const t = describe(c, now.value)
    out.unshift({ label: t.ref && t.kind !== 'Milestone' ? `${t.ref} ${c.title}` : c.title, to: { query: { at: c.id } } })
  }
  const last = out.at(-1)
  if (last) out[out.length - 1] = { label: last.label, active: true }
  return out
})

// N need you: each click goes to the next one.
const waiting = computed(() => {
  const order = [...layout.value.placed.keys()]
  return needing(cards.value).sort((a, b) => order.indexOf(a.id) - order.indexOf(b.id))
})
const needsCount = computed(() => waiting.value.reduce((n, c) => n + (c.needs?.length ?? 0), 0))
const needsWord = computed(() => (needsCount.value ? `${needsCount.value} ${needsCount.value === 1 ? 'needs' : 'need'} you` : 'Nothing needs you'))
function nextNeed() {
  const i = waiting.value.findIndex((c) => c.id === at.value)
  const next = waiting.value[(i + 1) % waiting.value.length]
  if (!next) return
  if (canvas.value && layout.value.placed.has(next.id)) canvas.value.go(next.id)
  else open(next.id)
}

const finding = ref(false)
const findUsed = ref(false)
watch(finding, (v) => (findUsed.value ||= v))
useBackClose(finding)
function onKey(e: KeyboardEvent) {
  if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey || textEntry(e.target) || (e.target as Element | null)?.closest?.('[role=dialog]')) return
  e.preventDefault()
  finding.value = true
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
  phone.addEventListener('change', onWidth)
  window.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => {
  for (const stop of stops) stop()
  window.clearTimeout(soon)
  watcher?.disconnect()
  phone.removeEventListener('change', onWidth)
  window.removeEventListener('keydown', onKey)
})

// slim: the card itself says what the sheet would repeat, or the window is
// low. Only its links are left.
const slim = computed(() => !!card.value && (['milestone', 'queue', 'plan'].includes(card.value.kind) || !layout.value.tall))
// The bar on top is as high as its text needs.
const covered = computed(() => ({ top: 4.5 * rem(), bottom: isPhone.value && card.value ? (slim.value ? 76 : 196) : 16 }))
const pill = 'pointer-events-auto flex h-11 items-center rounded-lg border border-(--border-strong) bg-(--surface)'
// On the map the header floats over the cards.
const headerUi = computed(() => ({
  root: ['border-0 py-0', list.value ? 'mb-3' : 'pointer-events-none absolute inset-x-3 top-3 z-20'],
  wrapper: 'flex-row flex-nowrap items-center justify-start gap-2',
  title: [pill, 'shrink-0 px-3 text-base font-semibold text-(--text)'],
  links: 'flex min-w-0 flex-1 flex-nowrap items-center gap-2',
}))
</script>

<template>
  <div ref="page" class="relative" :class="list ? 'page' : 'flex max-tablet:h-[calc(100dvh-57px-var(--bottombar)-env(safe-area-inset-top)-env(safe-area-inset-bottom))]'" data-map>
    <UPageHeader title="Map" :ui="headerUi">
      <template #links>
        <div v-if="trail.length && !list" :class="pill" class="min-w-0 overflow-hidden px-3 max-desktop:hidden" data-map-trail>
          <UBreadcrumb :items="trail" aria-label="Card in view" :ui="{ list: 'min-w-0 gap-1', link: 'text-meta', linkLabel: 'max-w-[24ch] truncate', separatorIcon: 'size-4' }" />
        </div>
        <div :class="pill" class="ms-auto shrink-0 px-0.5" role="group" aria-label="Map controls">
          <MapHealth :problems="map?.problems ?? null" :connected="connected" :now="now" />
          <UButton color="neutral" variant="ghost" :disabled="!needsCount" :aria-label="needsWord" data-map-needs @click="nextNeed">
            <span class="size-2.5 shrink-0 rounded-sm" :class="needsCount ? 'bg-(--accent-2)' : 'bg-(--border-strong)'" aria-hidden="true" />
            <span class="max-tablet:hidden">{{ needsWord }}</span>
            <span class="tablet:hidden">{{ needsCount }}</span>
          </UButton>
          <UTooltip text="Find (/)">
            <UButton color="neutral" variant="ghost" icon="i-lucide-search" aria-label="Find on the map" aria-haspopup="dialog" @click="finding = true" />
          </UTooltip>
          <UTooltip v-if="list" text="Show the map">
            <UButton color="neutral" variant="ghost" icon="i-lucide-waypoints" aria-label="Show the map" class="max-tablet:min-h-11 max-tablet:min-w-11 max-tablet:justify-center" :to="{ query: {} }" />
          </UTooltip>
          <template v-else>
            <UTooltip text="Show as a list">
              <UButton color="neutral" variant="ghost" icon="i-lucide-list-tree" aria-label="Show as a list" class="max-tablet:min-h-11 max-tablet:min-w-11 max-tablet:justify-center" :to="{ query: { view: 'list' } }" />
            </UTooltip>
            <UTooltip text="Whole map (0)">
              <UButton color="neutral" variant="ghost" icon="i-lucide-maximize" aria-label="Whole map" @click="canvas?.go(null)" />
            </UTooltip>
          </template>
        </div>
      </template>
    </UPageHeader>

    <template v-if="list">
      <MapList v-if="cards.length" :cards="cards" :now="now" />
      <UEmpty v-else-if="map" title="No projects" description="The map shows a project as soon as you may see one." />
    </template>
    <template v-else>
      <MapCanvas ref="canvas" class="min-h-0 flex-1" :layout="layout" :links="map?.links ?? []" :now="now" :asked="asked" :at="at" :covered="covered" @look="look" @open="open" />
      <UEmpty v-if="map && !cards.length" class="absolute inset-0 m-auto h-fit" title="No projects" description="The map shows a project as soon as you may see one." />
      <!-- On a phone a card never gets big enough to name the cards around it. -->
      <section v-if="isPhone && card && text" class="absolute inset-x-0 bottom-0 z-20 overflow-hidden rounded-t-lg border-t border-(--border-strong) bg-(--surface) px-4" :class="slim ? 'flex h-15 items-center gap-2' : 'grid h-45 content-start gap-1 py-3'" aria-label="Card in view" data-map-sheet>
        <div v-if="!slim" class="flex items-center gap-2 text-meta text-(--text-2)">
          <Badge :tone="text.tone === 'muted' ? 'neutral' : text.tone">{{ text.word }}</Badge>
          <span class="truncate">{{ text.kind }} {{ text.ref }}</span>
          <UButton v-if="cardPage" class="ms-auto min-h-11" size="sm" color="neutral" variant="outline" :to="cardPage" label="Open page" />
        </div>
        <span v-if="!slim" class="line-clamp-2 text-map-title font-medium [overflow-wrap:anywhere]">{{ text.title }}</span>
        <span v-if="!slim" class="line-clamp-1 text-map text-(--text-2)">{{ text.line }}</span>
        <nav v-if="near.length" class="flex min-w-0 flex-1 gap-2 overflow-hidden" aria-label="Connected cards">
          <UButton v-for="c in slim ? near.slice(0, 3) : near" :key="c.id" class="min-h-11 min-w-0 flex-1" size="sm" color="neutral" variant="soft" :icon="describe(c, now).icon" :to="{ query: { at: c.id } }" :label="describe(c, now).ref || c.title" :ui="{ label: 'truncate' }" />
        </nav>
        <UButton v-if="slim && cardPage" class="ms-auto min-h-11 shrink-0" size="sm" color="neutral" variant="outline" :to="cardPage" label="Open page" />
      </section>
    </template>
    <MapFind v-if="findUsed" v-model:open="finding" :cards="cards" :now="now" :fullscreen="isPhone" />
  </div>
</template>
