<script setup lang="ts">
// The live map as a nested list: the same cards, for a screen reader, the
// keyboard and small screens. A project's milestones and plans come under it,
// their issues, agents and merge requests under them, and the drafts of a plan with
// their requirements. An issue at work is one row,
// which says what its large card does. Each row links to the
// card's page, else to GitLab. Open leads to its page here (MapPage), Talk opens
// the panel on it.
import { computed } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import Badge from '../components/Badge.vue'
import ExtLink from '../components/ExtLink.vue'
import type { MapCard } from '../generated/views'
import { inboxRoute } from '../inboxRoute'
import type { Parts } from './atWork'
import { describe, pageOf, removedNames } from './describe'
import MapChange from './MapChange.vue'
import MapSeal from './MapSeal.vue'
import { pageAt, pageFor } from './pages'
import { saidOf, workText } from './workCard'

const props = defineProps<{ cards: MapCard[]; parts?: Map<string, Parts>; now: number; parent?: string }>()
const emit = defineEmits<{ act: [id: string, keys: boolean] }>()
// The quiet projects come last, and drafts and requirements in their own order.
const rank = (c: MapCard) => (c.kind === 'project' && c.state === 'idle' ? 1 : ((c.draftInfo ?? c.requirementInfo)?.position ?? 0))
const rows = computed(() =>
  props.cards
    .filter((c) => (c.parent ?? '') === (props.parent ?? ''))
    .sort((a, b) => rank(a) - rank(b))
    .map((card) => ({ card, text: describe(card, props.now), page: pageOf(card), over: pageFor(card, () => undefined, []) === card.id, more: props.cards.some((c) => c.parent === card.id) })),
)
const lineOf = (c: MapCard, line: string) => {
  const parts = props.parts?.get(c.id)
  const removed = c.draftInfo?.removed
  return parts ? workText(saidOf(c, props.now, parts)) : removed?.length ? `${line} · Removed: ${removedNames(removed)}` : line
}
const title = 'min-w-0 font-semibold [overflow-wrap:anywhere]'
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
        <RouterLink v-for="n in r.card.needs" :key="n.key" :to="inboxRoute(n)" class="inline-flex min-h-6 items-center text-meta font-semibold text-(--tone-warning-fg)">Needs you: {{ n.title || r.text.title }}</RouterLink>
        <UButton v-if="r.over" color="neutral" variant="ghost" size="xs" icon="i-lucide-maximize-2" class="max-tablet:min-h-11 max-tablet:min-w-11 max-tablet:justify-center" :to="pageAt(r.card.id, 'map', 'list')" :aria-label="`Open: ${[r.text.ref, r.text.title].filter(Boolean).join(' ')}`" data-map-row-open />
        <UButton v-if="r.card.kind !== 'requirement'" color="neutral" variant="ghost" size="xs" icon="i-lucide-message-square" class="max-tablet:min-h-11 max-tablet:min-w-11 max-tablet:justify-center" :aria-label="`Talk: ${[r.text.ref, r.text.title].filter(Boolean).join(' ')}`" data-map-row-talk @click="emit('act', r.card.id, !$event.detail)" />
      </div>
      <MapList v-if="r.more" :cards="cards" :parts="parts" :now="now" :parent="r.card.id" @act="(id, keys) => emit('act', id, keys)" />
    </li>
  </ul>
</template>
