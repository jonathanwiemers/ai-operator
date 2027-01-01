<script setup lang="ts">
// The live map as a nested list: the same cards, for a screen reader, the
// keyboard and small screens. A project's milestones and plans come under it,
// their issues, agents and merge requests under them, and the drafts of a plan with
// their requirements. An issue at work is one row,
// which says what its large card does. Each row links to the
// card's page, else to GitLab. Open leads to its page here (MapPage), Talk opens
// the panel on it. On the map of a project its finished milestones come last, by month.
import { computed, inject } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import Badge from '../components/Badge.vue'
import ExtLink from '../components/ExtLink.vue'
import type { MapCard } from '../generated/views'
import { inboxRoute } from '../inboxRoute'
import { needName } from '../needText'
import { insideKey, mapAt, pageAt } from './address'
import type { Parts } from './atWork'
import { describe, doneWords, pageOf, removedNames } from './describe'
import MapChange from './MapChange.vue'
import MapSeal from './MapSeal.vue'
import { pageFor } from './pages'
import { onShelf, type AnyCard } from './past'
import { saidOf, workText } from './workCard'

const props = defineProps<{ cards: AnyCard[]; parts?: Map<string, Parts>; now: number; parent?: string }>()
const emit = defineEmits<{ act: [id: string, keys: boolean]; month: [id: string] }>()
const inside = inject(insideKey, undefined)
// The quiet projects come last, and drafts and requirements in their own order.
const rank = (c: AnyCard) => (c.kind === 'month' ? 1e6 : c.kind === 'past' ? 1e5 : c.kind === 'project' && c.state === 'idle' ? 1 : ((c.draftInfo ?? c.requirementInfo)?.position ?? 0))
const rows = computed(() =>
  props.cards
    .filter((c) => (c.parent ?? '') === (props.parent ?? ''))
    .sort((a, b) => rank(a) - rank(b))
    .map((card) => ({ card, text: describe(card, props.now), page: pageOf(card), over: pageFor(card, () => undefined, []) === card.id, more: props.cards.some((c) => c.parent === card.id) })),
)
const lineOf = (c: AnyCard, line: string) => {
  const parts = props.parts?.get(c.id)
  const removed = c.draftInfo?.removed
  return parts ? workText(saidOf(c as MapCard, props.now, parts)) : removed?.length ? `${line} · Removed: ${removedNames(removed)}` : line
}
// A line of a title is 24 px high, as the links beside it: the least to tap.
const title = 'min-w-0 font-semibold leading-6 [overflow-wrap:anywhere]'
</script>

<template>
  <ul class="m-0 list-none p-0" :class="parent && 'ms-3 border-s border-(--border) ps-3 tablet:ms-5'" :data-map-list="parent ? undefined : ''">
    <li v-for="r in rows" :key="r.card.id" :data-map-row="r.card.id">
      <div class="flex min-h-11 flex-wrap items-center gap-x-2 gap-y-0.5 py-1 tablet:min-h-8">
        <MapSeal :kind="r.card.kind" :mark="r.text.mark" class="h-4" />
        <Badge :tone="r.text.tone === 'muted' ? 'neutral' : r.text.tone">{{ r.text.word }}</Badge>
        <MapChange v-if="r.text.change" :change="r.text.change" />
        <span class="text-meta text-(--text-2)">{{ r.text.kind }} {{ r.text.ref }}</span>
        <RouterLink v-if="r.page" :to="r.page" class="row-link" :class="title">{{ r.text.title }}</RouterLink>
        <ExtLink v-else-if="r.card.url" :href="r.card.url" :class="title">{{ r.text.title }}</ExtLink>
        <span v-else :class="title">{{ r.text.title }}</span>
        <span class="text-meta text-(--text-2) [overflow-wrap:anywhere]">{{ lineOf(r.card, r.text.line) }}</span>
        <RouterLink v-if="r.card.projectInfo?.done && !inside" :to="mapAt({ inside: r.card.id, list: true })" class="inline-flex min-h-6 items-center text-meta" :aria-label="`${doneWords(r.card.projectInfo.done)} in ${r.text.title}`" data-map-row-done>{{ doneWords(r.card.projectInfo.done) }}</RouterLink>
        <RouterLink v-for="n in r.card.needs" :key="n.key" :to="inboxRoute(n)" class="inline-flex min-h-6 items-center text-meta font-semibold text-(--tone-warning-fg)">Needs you: {{ needName(n, now, r.card.title) || r.text.title }}</RouterLink>
        <UButton v-if="r.over" color="neutral" variant="ghost" size="xs" icon="i-lucide-maximize-2" class="max-tablet:min-h-11 max-tablet:min-w-11 max-tablet:justify-center" :to="pageAt(r.card.id, 'map', { inside, list: true })" :aria-label="`Open: ${[r.text.ref, r.text.title].filter(Boolean).join(' ')}`" data-map-row-open />
        <UButton v-if="r.card.kind === 'project' && !inside" color="neutral" variant="ghost" size="xs" icon="i-lucide-maximize-2" class="max-tablet:min-h-11 max-tablet:min-w-11 max-tablet:justify-center" :to="mapAt({ inside: r.card.id, list: true })" :aria-label="`Open: ${r.text.title}`" data-map-row-open />
        <UButton v-if="r.card.monthInfo && !r.card.monthInfo.newest" color="neutral" variant="ghost" size="xs" :icon="r.card.monthInfo.open ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'" class="max-tablet:min-h-11 max-tablet:min-w-11 max-tablet:justify-center" :aria-label="`Milestones of ${r.text.title}`" :aria-expanded="r.card.monthInfo.open" data-map-row-month @click="emit('month', r.card.id)" />
        <UButton v-if="r.card.kind !== 'requirement' && !onShelf(r.card)" color="neutral" variant="ghost" size="xs" icon="i-lucide-message-square" class="max-tablet:min-h-11 max-tablet:min-w-11 max-tablet:justify-center" :aria-label="`Talk: ${[r.text.ref, r.text.title].filter(Boolean).join(' ')}`" data-map-row-talk @click="emit('act', r.card.id, !$event.detail)" />
      </div>
      <MapList v-if="r.more" :cards="cards" :parts="parts" :now="now" :parent="r.card.id" @act="(id, keys) => emit('act', id, keys)" @month="(id) => emit('month', id)" />
    </li>
  </ul>
</template>
