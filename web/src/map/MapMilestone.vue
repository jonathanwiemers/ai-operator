<script setup lang="ts">
// A milestone, or the loose issues, on the live map: a sheet with its text and
// its bar on top. The issues in it are cards of their own. Without any the
// sheet is a card like the others.
// The band is as wide as the sheet on every frame of a zoom, so its bar and its
// links stay at the edge. Its title keeps the width it was laid out for, so it
// does not wrap anew on the way: what is wider goes between it and the links.
import { computed } from 'vue'
import { namedOf } from './atWork'
import { barWords, describe, type Mark } from './describe'
import { lines, rem, stateLook, type Face } from './face'
import MapHead from './MapHead.vue'
import MapLinks from './MapLinks.vue'
import MapCardNeeds from './MapCardNeeds.vue'
import MapMark from './MapMark.vue'
import MapPaper from './MapPaper.vue'
import MapSeal from './MapSeal.vue'

const props = defineProps<Face>()
const holds = computed(() => props.head !== undefined)
const top = computed(() => ({ ...props.room, h: props.head && !props.alone ? Math.floor(props.room.w * props.head) - 4 : props.room.h }))
const info = computed(() => props.card.milestoneInfo)
const count = computed(() => (props.card.kind === 'milestone' && info.value?.total ? `${info.value.merged}${props.room.w > 400 ? ' of ' : '/'}${info.value.total}${props.room.w > 400 ? ' merged' : ''}` : ''))
const more = computed(() => [props.card.kind === 'milestone' && info.value?.total ? '' : props.text.line, props.bar?.length ? barWords(props.bar) : '', ...props.text.facts.filter((f) => !f.label.includes('need')).map((f) => `${f.label}: ${f.text}`)].filter(Boolean).join(' · '))
// counted: the count fits whole beside the number and the sign.
const counted = computed(() => !!count.value && (!props.alone || (props.text.ref.length + count.value.length) * props.room.line * 0.41 + props.room.line * 1.2 + 32 <= props.room.w))
const needs = computed(() => props.card.needs ?? [])
// A milestone in view is at least 584 px wide in a wide window (fitSheet), however much
// is in it, and has its links then, unless large text makes them too high for its head:
// the edge, a button, a gap and the bar are 2.25 rem, and a little is free below them.
const links = computed(() => props.step > (holds.value && props.head! < 0.2 && (props.room.w < 560 || top.value.h + 4 < rem() * 2.2) ? 3 : 2))
// meta: its state and its links have a row of their own below its title. A low
// milestone has them in its seal alone.
const meta = computed(() => rows.value > 1 && fits.value.meta)
// ref: its number stands before its title.
const ref = computed(() => rows.value > 1 && props.room.w > 400 && !!props.text.ref)
// named are the issues at work, a row each below its title, while their cards are too
// small to say theirs. Its own title has a line before them, and what is left after
// them. rowHigh is what a row takes with its gap.
const rowHigh = computed(() => props.room.line + 3)
const named = computed(() => {
  const { cards, more } = props.alone && props.busy?.length ? namedOf(props.busy, Math.floor((top.value.h - 18 - props.room.line * 1.3) / rowHigh.value)) : { cards: [], more: 0 }
  return { rows: cards.map((card) => ({ card, mark: describe(card, props.now).mark })), more: more && (cards.length ? `${more} more` : `${more} at work`) }
})
// fits is what there is room for: rows of text, lines of the title, the facts
// (more), asks, a row of buttons for what needs its owner, and beside, the links next
// to the title. In a window that is higher
// than wide the links stand in the first row, so that the title has the whole
// width, on two lines if there is room. With large text they go beside the
// title, and then the first row goes: the title and the bar always show.
const fits = computed(() => {
  // Its name comes first, before its bar.
  const taken = (named.value.rows.length + (named.value.more ? 1 : 0)) * rowHigh.value
  const rows = Math.max(1, lines(top.value, (holds.value ? 10 : 14) + taken))
  if (props.alone) return { rows: Math.min(rows, 4), titled: Math.min(3, Math.max(1, rows - 1)), more: false, asks: false, beside: true, meta: true }
  const asked = rows > 5 && needs.value.length > 0
  if (!holds.value) return { rows, titled: props.room.whole ? 3 : 1, more: true, asks: asked, beside: rows < 2, meta: true }
  // In rem, as in the template: the edge, the gaps and the bar, a row, a button,
  // a line of the title.
  const unit = rem()
  const [h, gap] = [top.value.h / unit, rows > 4 ? 0.25 : 0.125]
  const [edge, button, line] = [(rows > 4 ? 1 : 0.625) + gap * 2, Math.max(1.5, 24 / unit), props.step > 3 ? 1.35 : 1.22]
  if (props.head! < 0.2) {
    // In a low one the links have no row of their own, nor in a lower one its
    // state.
    const meta = h >= 4.25 && h - edge - line >= (links.value ? button : 0.975)
    const more = h - edge - line - button >= gap + 1.1
    // What needs its owner takes the row of its state in a low one, which the colour of
    // its buttons says too.
    if (needs.value.length && links.value && !(asked && more) && h - edge - button * 2 >= 0) return { rows, titled: 1, more: false, asks: true, beside: true, meta: false }
    return { rows, titled: 1, more, asks: asked && more, beside: !meta, meta }
  }
  const left = h - edge - (links.value ? button : 0.975) - line
  if (rows > 1 && left >= 0) {
    const asks = asked ? gap + button : 0
    const titled = left - asks >= line ? 2 : 1
    const more = left - (titled - 1) * line >= (asks || gap + 1.1)
    return { rows, titled, more, asks: asked && more, beside: false, meta: true }
  }
  return { rows: rows > 1 && h - edge - 0.975 - button >= 0 ? rows : Math.min(rows, 1), titled: 1, more: false, asks: false, beside: true, meta: true }
})
const rows = computed(() => fits.value.rows)
// below: on a phone the seal stands in the row of the links, so that the title has
// the whole width for its two lines. With large text that row has no room for it.
const below = computed(() => meta.value && links.value && !fits.value.beside && props.room.w <= 400 && props.room.w >= rem() * 18.75)
// spare is what a single row leaves for the edges and the bar. snug: little.
const spare = computed(() => (rows.value > 1 ? Infinity : top.value.h + (holds.value ? 4 : 0) - props.room.line))
const snug = computed(() => spare.value < 16)
// inner is the width of a row when the zoom last rested, see the padding.
const inner = computed(() => props.room.w * 0.95484 + 2)
const colour: Record<Mark, string> = { done: 'bg-(--map-done)', run: 'bg-(--map-run)', needs: 'bg-(--map-needs)', fail: 'bg-(--map-stuck)', wait: 'bg-(--border-strong)', pause: 'bg-(--border-strong)', off: 'bg-(--border-strong)', slow: 'bg-(--map-run)', idle: 'bg-(--border-strong)' }
</script>

<template>
  <!-- w-full, not inset-x-0: without a width of its own the min-height would go through the
       aspect ratio to the width, and push the bar past the edge while one zooms out. -->
  <component :is="holds ? 'div' : MapPaper" :id="card.id" :room="top" :class="[holds && 'absolute left-0 top-0 w-full max-h-full flex flex-col overflow-clip pb-1 [container-type:inline-size] *:shrink-0', [alone ? 'px-2' : holds ? 'px-[calc(2.258%-1px)]' : 'px-3', rows > 4 ? 'gap-1 pt-3' : snug ? 'gap-px' : 'gap-0.5 pt-1.5', snug && (spare < 8 ? 'justify-center pb-0!' : 'pt-0.5 pb-0!')], !holds && (rows > 2 ? 'pb-3' : 'pb-1')]" :style="holds ? { aspectRatio: alone ? undefined : 1 / head!, minHeight: `${top.h + 4}px` } : undefined">
    <div class="flex min-w-0 items-baseline" :class="snug ? 'gap-1' : 'gap-2'" :style="holds && !fits.beside ? { width: `${inner}px`, flex: 'none' } : undefined">
      <MapSeal v-if="!below" :kind="card.kind" :mark="text.mark" :class="rows < 2 ? 'h-3.5 self-center' : 'mt-0.5 h-4.5 self-start'" />
      <span v-if="ref" class="shrink-0 font-mono text-map-note text-(--text-2)">{{ text.ref }}</span>
      <span class="min-w-0 font-medium" :class="[['', 'truncate', 'line-clamp-2 [overflow-wrap:anywhere]', 'line-clamp-3 [overflow-wrap:anywhere]'][fits.titled], rows < 2 ? 'text-map' : room.w > 340 ? 'text-map-sheet' : 'text-map-title']" data-map-title>{{ card.title }}</span>
      <span v-if="count && (rows > 1 ? !alone : room.w > 200)" class="ms-auto shrink-0 text-map-note text-(--text-2)" data-map-count>{{ count }}</span>
      <span v-if="links && fits.beside" class="ms-auto flex shrink-0 gap-1.5" :style="holds ? { paddingInlineStart: `max(0px, 100cqw - ${inner}px)` } : undefined"><MapLinks :card="card" :step="step" :room="room" /></span>
    </div>
    <div v-if="meta" class="flex min-w-0 items-center gap-2">
      <MapSeal v-if="below" :kind="card.kind" :mark="text.mark" class="h-4.5" />
      <MapHead :face="{ card, text: ref ? { ...text, ref: '', kind: '' } : text, step }"><span v-if="alone && counted" class="text-map-note text-(--text-2)" data-map-count>{{ count }}</span><MapLinks v-if="links && !fits.beside" :card="card" :step="step" :room="room" /></MapHead>
    </div>
    <div v-if="fits.asks"><MapCardNeeds :card="card" :needs="needs" :most="3" class="flex-nowrap!" /></div>
    <span v-else-if="more && fits.more && rows > (holds ? 4 : 2)" class="truncate text-map text-(--text-2)">{{ more }}</span>
    <div v-if="named.rows.length || named.more" class="flex flex-col gap-[3px] text-map" data-map-named>
      <span v-for="{ card: c, mark } in named.rows" :key="c.id" class="flex h-[1.35em] min-w-0 items-center gap-1 rounded-sm bg-(--fill) px-1 text-(--ink)" :class="stateLook[mark]" :data-mark="mark"><MapMark :mark="mark" class="shrink-0" /><span class="shrink-0 font-mono text-map-note">#{{ c.iid }}</span><span class="truncate font-medium">{{ c.title }}</span></span>
      <span v-if="named.more" class="h-[1.35em] truncate px-1 text-(--text-2)">{{ named.more }}</span>
    </div>
    <div v-if="bar?.length && spare >= 8" :class="alone ? 'my-1' : 'my-auto'" class="flex h-1 shrink-0 gap-[3px]" data-map-bar aria-hidden="true">
      <span v-for="(s, i) in bar" :key="i" class="min-w-px rounded-full" :class="[colour[s.mark], s.mark === 'run' && 'animate-[map-glow_2.4s_ease-in-out_infinite]']" :style="{ flexGrow: s.n, flexBasis: 0 }" :data-mark="s.mark" />
    </div>
  </component>
</template>
