<script setup lang="ts">
// One card of the live map (docs/specs/desk-live-map.spec.md, "Decisions"): a
// coloured block with an icon from far away, then its title, its state, its
// facts, and close by everything with its links. MapCanvas gives the size, and
// --k, how much the text is enlarged; --head is the part of the height that
// is the card's own, since the issues of a milestone lie below. Texts are
// untrusted and cut: nothing scrolls in a card.
import UButton from '@nuxt/ui/components/Button.vue'
import UIcon from '@nuxt/ui/components/Icon.vue'
import { computed, defineAsyncComponent } from 'vue'
import Badge from '../components/Badge.vue'
import { safeURL } from '../format'
import type { MapCard } from '../generated/views'
import { inboxRoute } from '../inboxRoute'
import type { Step } from './camera'
import { describe, pageOf } from './describe'

const MapCost = defineAsyncComponent(() => import('./MapCost.vue'))

const props = defineProps<{ card: MapCard; step: Step; now: number; holds: boolean; round: boolean; current: boolean; marked: boolean; hot: boolean; connected: { word: string; cards: MapCard[] }[] }>()
// open: the camera goes to the card id, this one or one it is connected to,
// also when the address names it already.
const emit = defineEmits<{ open: [id: string] }>()

// A click with a key held opens a tab or a window, and this one stays.
function onClick(e: MouseEvent, id: string) {
  if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey) emit('open', id)
}
const text = computed(() => describe(props.card, props.now))
const needs = computed(() => props.card.needs ?? [])
const name = computed(() => [text.value.kind, text.value.ref, text.value.title].filter(Boolean).join(' '))
const label = computed(() => `${name.value}, ${text.value.word}${needs.value.length ? ', needs you' : ''}`)
const to = computed(() => ({ name: 'map' as const, query: { at: props.card.id } }))
const page = computed(() => pageOf(props.card))
const gitlab = computed(() => safeURL(props.card.url))

// Far away a card is its state's colour; close by it is paper with an edge.
const far = computed(() => props.step < 2 || (props.step === 2 && !props.holds))
const running = computed(() => props.card.state === 'running')
const look = computed(() => {
  const edge = props.card.kind === 'plan' ? 'border-dashed' : ''
  if (needs.value.length) return [edge, 'border-(--accent-2)', far.value ? 'bg-(--accent-2) text-(--on-accent-2)' : 'border-2 bg-(--surface)']
  if (far.value) return [edge, farLook[text.value.tone], running.value && props.card.kind !== 'plan' && props.card.kind !== 'project' ? strong : '']
  return [edge, 'bg-(--surface)', running.value ? 'border-2 border-(--tone-progress-fg)' : text.value.tone === 'danger' ? 'border-2 border-(--tone-danger-fg)' : 'border-(--border-strong)']
})
const strong = 'bg-(--tone-progress-fg)! text-(--surface)!'
const farLook = {
  neutral: 'border-(--border-strong) bg-(--surface) text-(--text)',
  muted: 'border-(--border) bg-(--surface) text-(--text-2)',
  info: 'border-(--tone-info-fg) bg-(--tone-info-bg) text-(--tone-info-fg)',
  progress: 'border-(--tone-progress-fg) bg-(--tone-progress-bg) text-(--tone-progress-fg)',
  success: 'border-(--tone-success-bg) bg-(--tone-success-bg) text-(--tone-success-fg)',
  warning: '',
  danger: 'border-(--tone-danger-fg) bg-(--tone-danger-bg) text-(--tone-danger-fg)',
}
// A face is scaled, so it stacks as one: it lies over the card's link (z-1), and
// lets clicks through but on the buttons in what has link.
const face = 'pointer-events-none absolute z-2 top-0 left-0 h-[calc(100%*var(--head)/var(--k))] w-[calc(100%/var(--k))] origin-top-left scale-(--k) overflow-clip'
const link = '[&_a]:pointer-events-auto [&_button]:pointer-events-auto'
// However small the card is drawn, a button keeps the 24 px of WCAG 2.2.
const tap = 'min-h-[calc(24px/var(--k))]'
const facts = computed(() => (props.holds ? [] : text.value.facts))
</script>

<template>
  <article
    class="absolute top-0 left-0 overflow-clip border [contain:strict] has-[>a:focus-visible]:outline-2 has-[>a:focus-visible]:outline-offset-2 has-[>a:focus-visible]:outline-(--focus)"
    :class="[look, round ? 'rounded-full' : step ? 'rounded-lg' : 'rounded-sm', hot && !far && 'border-(--focus)!']"
    :data-step="step"
    :data-state="card.state"
  >
    <RouterLink :to="to" class="absolute inset-0 z-1 cursor-pointer outline-none!" :aria-label="label" :aria-current-value="current ? 'location' : 'false'" data-map-link draggable="false" @click="onClick($event, card.id)" />
    <!-- A card that needs an owner lies in this one. -->
    <span v-if="marked && !needs.length" class="pointer-events-none absolute top-1 left-1 z-3 size-2 rounded-full bg-(--accent-2)" data-map-marked aria-hidden="true" />

    <div v-if="step === 0" :class="face" class="grid place-items-center">
      <UIcon :name="needs.length ? 'i-lucide-hand' : text.icon" class="size-7" />
    </div>

    <div v-else-if="step === 1" :class="[face, round && 'items-center text-center']" class="flex flex-col justify-center gap-0.5 px-2 py-1">
      <span class="truncate text-xs">{{ round ? text.kind : text.ref || text.kind }}</span>
      <span class="line-clamp-2 text-xs leading-tight font-semibold [overflow-wrap:anywhere]">{{ round ? text.ref || text.word : text.title }}</span>
    </div>

    <div v-else-if="round" :class="face" class="flex flex-col items-center justify-center gap-1 px-[12%] text-center">
      <span class="text-xs">{{ text.kind }} {{ text.ref }}</span>
      <span class="line-clamp-3 leading-tight font-semibold [overflow-wrap:anywhere]" :class="step > 2 ? 'text-lg' : 'text-sm'">{{ card.kind === 'pipeline' ? text.word : text.title }}</span>
      <span v-if="step > 2" class="text-sm text-(--text-2)">{{ text.word }} · {{ text.line }}</span>
      <template v-if="step > 2">
        <span v-for="f in text.facts.slice(0, step > 3 ? 4 : 2)" :key="f.label" class="line-clamp-2 max-w-full text-meta [overflow-wrap:anywhere]">
          <span class="text-(--text-2)">{{ f.label }}:</span> {{ f.text }}
        </span>
        <dl v-if="step > 3" class="m-0 grid justify-items-center gap-2 text-sm"><MapCost :card="card" /></dl>
        <span v-if="step > 3 && connected.length" :class="link" class="flex max-w-full flex-wrap justify-center gap-2" data-map-connected>
          <UButton v-for="o in connected.flatMap((c) => c.cards).slice(0, 3)" :key="o.id" size="sm" color="neutral" variant="outline" :icon="describe(o, now).icon" :to="{ name: 'map', query: { at: o.id } }" @click="onClick($event, o.id)" :label="describe(o, now).ref || o.title" :class="tap" class="max-w-60" :ui="{ label: 'truncate' }" />
        </span>
        <span :class="link" class="mt-1 flex gap-2">
          <UButton v-if="page" :class="tap" size="sm" color="neutral" variant="outline" :to="page" label="Open page" />
          <UButton v-if="gitlab" :class="tap" size="sm" color="neutral" variant="outline" :to="gitlab" target="_blank" label="GitLab" trailing-icon="i-lucide-external-link" />
        </span>
      </template>
    </div>

    <div v-else-if="step === 2" :class="face" class="flex flex-col gap-0.5 px-3" :style="{ paddingBlock: holds ? '6px' : '10px' }">
      <span v-if="!holds" class="flex justify-between gap-2 text-xs">
        <span class="truncate">{{ text.ref || text.kind }}</span>
        <span class="shrink-0">{{ needs.length ? 'Needs you' : text.word }}</span>
      </span>
      <span class="text-sm leading-tight font-semibold [overflow-wrap:anywhere]" :class="holds ? 'line-clamp-1' : 'line-clamp-3'">{{ text.title }}</span>
      <span class="text-xs leading-tight" :class="holds ? 'truncate' : 'line-clamp-2'">{{ holds ? `${needs.length ? 'Needs you' : text.word} · ${text.line}` : text.line }}</span>
    </div>

    <div v-else :class="[face, step > 3 ? 'gap-1.5 px-6 py-5' : holds ? 'gap-0.5 px-4 py-2' : 'gap-1.5 px-4 py-3']" class="flex flex-col" data-map-face>
      <div class="flex items-center gap-2 text-meta text-(--text-2)">
        <Badge :tone="text.tone === 'muted' ? 'neutral' : text.tone" :dot="running" :pulse="running">{{ text.word }}</Badge>
        <span class="truncate">{{ text.kind }} {{ text.ref }}</span>
        <span :class="link" class="ms-auto flex shrink-0 gap-2">
          <UButton v-if="page" :class="tap" size="xs" color="neutral" variant="outline" :to="page" label="Open page" />
          <UButton v-if="gitlab && (step > 3 || !page)" :class="tap" size="xs" color="neutral" variant="outline" :to="gitlab" target="_blank" label="GitLab" trailing-icon="i-lucide-external-link" />
        </span>
      </div>
      <span class="leading-snug font-semibold [overflow-wrap:anywhere]" :class="[step > 3 ? 'text-2xl' : 'text-lg', holds ? 'line-clamp-1' : 'line-clamp-3']">{{ text.title }}</span>
      <span class="text-sm text-(--text-2)" :class="holds ? 'truncate' : 'line-clamp-2'">
        {{ text.line }}<template v-if="holds"><template v-for="f in text.facts" :key="f.label"> · {{ f.label }}: {{ f.text }}</template></template>
      </span>
      <ul v-if="needs.length" :class="link" class="m-0 flex list-none flex-wrap gap-2 p-0">
        <li v-for="n in needs.slice(0, 3)" :key="n.key">
          <UButton size="sm" color="warning" variant="soft" icon="i-lucide-hand" :to="inboxRoute(n)" :label="n.title || 'Needs you'" :class="tap" class="max-w-80" :ui="{ label: 'truncate' }" />
        </li>
      </ul>
      <dl v-if="facts.length || step > 3" class="m-0 mt-1 grid gap-2 text-sm">
        <div v-for="f in facts" :key="f.label">
          <dt class="text-xs text-(--text-2)">{{ f.label }}</dt>
          <dd class="m-0 line-clamp-4 [overflow-wrap:anywhere]">{{ f.text }}</dd>
        </div>
        <MapCost v-if="step > 3 && !holds" :card="card" />
        <div v-for="c in holds ? [] : connected" :key="c.word" data-map-connected>
          <dt class="text-xs text-(--text-2)">{{ c.word }}</dt>
          <dd class="m-0 mt-1 flex flex-wrap gap-2" :class="link">
            <UButton v-for="o in c.cards.slice(0, 6)" :key="o.id" size="sm" color="neutral" variant="outline" :icon="describe(o, now).icon" :to="{ name: 'map', query: { at: o.id } }" @click="onClick($event, o.id)" :label="[describe(o, now).ref, o.title].filter(Boolean).join(' ')" :class="tap" class="max-w-80" :ui="{ label: 'truncate' }" />
          </dd>
        </div>
      </dl>
    </div>
  </article>
</template>
