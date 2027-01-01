<script setup lang="ts">
// The page at the end of the zoom (docs/specs/desk-live-map.spec.md, "L1. Pages at
// the end of the zoom"): what a card says when one reads it, over the whole map. It
// lies in the flow of the Desk's page, so that page scrolls, and nothing in it. What
// acts opens the panel (Map.vue).
// The band on top keeps the colour of the state while one reads.
import UBreadcrumb from '@nuxt/ui/components/Breadcrumb.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UPageHeader from '@nuxt/ui/components/PageHeader.vue'
import { computed, onBeforeUnmount, onMounted, useTemplateRef, type Component } from 'vue'
import type { InboxItem, MapCard, MapLink } from '../generated/views'
import { describe } from './describe'
import { stateLook } from './face'
import MapCardNeeds from './MapCardNeeds.vue'
import MapPageIssue from './MapPageIssue.vue'
import MapPageMilestone from './MapPageMilestone.vue'
import MapPagePast from './MapPagePast.vue'
import MapPagePlan from './MapPagePlan.vue'
import MapSeal from './MapSeal.vue'
import { pushed, spend } from './pages'
import type { Focus } from './panelState'
import type { AnyCard } from './past'

const props = defineProps<{
  card: AnyCard
  cards: MapCard[]
  links: MapLink[]
  now: number
  trail: { label: string; to?: object; active?: boolean }[]
  // home: back leads to the map or its list, else to the page one came from.
  home: boolean
  list: boolean
  // gone: the card is not on the map any more, so this is the last one knows.
  gone: boolean
}>()
const emit = defineEmits<{ ready: []; back: []; map: []; act: [id: string, focus: Focus, need?: string] }>()

const back = computed(() => (props.home ? `Back to the ${props.list ? 'list' : 'map'}` : 'Back'))
const root = useTemplateRef<HTMLElement>('root')
const text = computed(() => describe(props.card, props.now))
const needs = computed<InboxItem[]>(() => (props.gone ? [] : (props.card.needs ?? [])))
const parts: Partial<Record<AnyCard['kind'], Component>> = { milestone: MapPageMilestone, queue: MapPageMilestone, issue: MapPageIssue, plan: MapPagePlan, past: MapPagePast }

function onPress(e: MouseEvent) {
  const need = (e.target as Element).closest<HTMLElement>('[data-map-need-button]')?.dataset.mapNeedButton
  if (need !== undefined) emit('act', props.card.id, e.detail ? '' : 'panel', need)
}

// Two fingers that come together lead out, one page each time. On a trackpad that
// is a wheel with ctrlKey, which would else zoom the whole Desk.
function onWheel(e: WheelEvent) {
  const push = pushed(e.timeStamp)
  if (!e.ctrlKey) return
  e.preventDefault()
  if (push !== 'new' || e.deltaY <= 0) return
  spend()
  emit('back')
}
let spread = 0
const between = (t: TouchList) => Math.hypot(t[0]!.clientX - t[1]!.clientX, t[0]!.clientY - t[1]!.clientY)
function onTouch(e: TouchEvent) {
  if (e.touches.length !== 2) spread = 0
  else if (e.type === 'touchstart') spread = between(e.touches)
  else if (spread && between(e.touches) < spread * 0.75) {
    spread = 0
    emit('back')
  }
}
onMounted(() => {
  // Not passive: the Desk must not zoom.
  root.value!.addEventListener('wheel', onWheel, { passive: false })
  emit('ready')
})
onBeforeUnmount(() => root.value?.removeEventListener('wheel', onWheel))

const pill = 'flex h-11 items-center rounded-lg border border-(--border-strong) bg-(--surface) text-(--text)'
// The band keeps free what the panel's column covers, see Map.vue.
const wide = 'mx-auto w-full max-w-[1160px] px-5 max-tablet:px-4'
</script>

<template>
  <article ref="root" class="min-h-[inherit] touch-pan-y bg-(--paper) text-(--text) outline-none" :class="stateLook[text.mark]" tabindex="-1" :aria-label="`${text.kind} ${card.title}`" :data-map-page="card.id" :data-mark="text.mark" @click="onPress" @touchstart.passive="onTouch" @touchmove.passive="onTouch" @touchend.passive="onTouch">
    <div class="sticky top-0 z-10 flex items-center gap-2 bg-(--fill) px-3 py-3 max-tablet:top-[calc(57px+env(safe-area-inset-top))]" data-map-page-band>
      <div :class="pill" class="shrink-0 px-0.5">
        <UButton color="neutral" variant="ghost" icon="i-lucide-arrow-left" class="max-tablet:min-h-11 max-tablet:min-w-11 max-tablet:justify-center" :aria-label="back" :label="back" :ui="{ label: 'max-tablet:hidden' }" data-map-page-back @click="emit('back')" />
        <UButton v-if="!home" color="neutral" variant="ghost" icon="i-lucide-waypoints" class="max-tablet:min-h-11 max-tablet:min-w-11 max-tablet:justify-center" :aria-label="`Back to the ${list ? 'list' : 'map'}`" data-map-page-map @click="emit('map')" />
      </div>
      <div v-if="trail.length > 1" :class="pill" class="min-w-0 overflow-hidden px-3 max-desktop:hidden">
        <UBreadcrumb :items="trail" aria-label="Page" :ui="{ list: 'min-w-0 gap-1', link: 'text-meta', linkLabel: 'max-w-[24ch] truncate', separatorIcon: 'size-4' }" />
      </div>
      <slot name="controls" />
    </div>
    <div class="bg-(--fill) pb-6 text-(--ink)" data-map-page-hero>
      <div :class="wide" class="flex items-start gap-5 max-tablet:gap-3">
        <MapSeal :kind="card.kind" :mark="text.mark" inked class="mt-1 h-18 max-tablet:h-11" />
        <UPageHeader class="min-w-0 flex-1" :title="card.title" :ui="{ root: 'border-0 py-0', headline: 'mb-0.5 text-sm font-semibold text-(--ink)', title: 'text-2xl font-bold text-(--ink) [overflow-wrap:anywhere] tablet:text-3xl', description: 'mt-1 text-base text-(--ink)' }">
          <template #headline><span data-map-page-state>{{ [`${text.kind} ${text.ref}`.trim(), text.word].join(' · ') }}</span></template>
          <template v-if="text.line" #description>{{ text.line }}</template>
        </UPageHeader>
      </div>
    </div>
    <div :class="wide" class="@container pt-6 pb-16">
      <p v-if="gone" class="mt-0 mb-5 text-map" role="status">This is no longer on the map. The page stays until you leave it.</p>
      <div v-if="needs.length" class="mb-5" data-map-page-needs><MapCardNeeds :card="card as MapCard" :needs="needs" :most="needs.length + 1" spare /></div>
      <component :is="parts[card.kind]" :card="card" :cards="cards" :links="links" :now="now" @act="(focus: Focus) => emit('act', card.id, focus)" />
    </div>
  </article>
</template>
