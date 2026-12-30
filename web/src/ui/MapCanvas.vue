<script setup lang="ts">
// The live map's canvas (docs/contributing/web-ui.md, "MapCanvas"): the cards
// of a layout, the lines between them, and the camera. The wheel and two
// fingers zoom, dragging moves, a click on a card flies to it. The page does
// not scroll here. Every card is a link to /map?at=<id>, so a click, Enter, a
// new tab and Back work as everywhere.
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { clamp, faceScale, fit, flight, onScreen, openFrom, stepOf, visible, zoomAt, type Box, type Cam, type Flight, type View } from '../map/camera'
import { inside, linesOf } from '../map/lines'
import { connections } from '../map/describe'
import MapCardView from '../map/MapCardView.vue'
import { headShare, isRound, type Layout, type Placed } from '../map/places'
import type { MapLink } from '../generated/views'
import { textEntry } from '../textEntry'

const props = defineProps<{
  layout: Layout
  links: MapLink[]
  now: number
  // asked is the card in the address, null for the whole map; at is that card,
  // or the closest one around it once it is gone.
  asked: string | null
  at: string | null
  // covered is what lies over the canvas on each side, in pixels.
  covered: Pick<View, 'top' | 'bottom'>
}>()
// look: zooming led to another card, or to the whole map, see looking().
// open: a key or a click led there.
const emit = defineEmits<{ look: []; open: [id: string | null] }>()

const stage = useTemplateRef<HTMLElement>('stage')
const size = ref({ w: 0, h: 0 })
const view = computed<View>(() => ({ ...size.value, left: 16, right: 16, ...props.covered }))
const cam = shallowRef<Cam>({ x: 0, y: 0, s: 1 })
const boxOf = (id: string | null): Box => (id && props.layout.placed.get(id)?.box) || props.layout.all
const calm = window.matchMedia('(prefers-reduced-motion: reduce)')

// looking is the card the window is on, also while the camera still flies there.
let looking: string | null = null
// settled: the camera shows looking exactly, so a new size of the window keeps it.
let settled = true

// from is the time of the flight's first frame, 0 before it.
let flying: { path: Flight; from: number } | null = null
let goal: { s: number; x: number; y: number } | null = null
let frame = 0
let last = 0

function run() {
  if (frame) return
  last = 0
  frame = requestAnimationFrame(step)
}
function step(at: number) {
  frame = 0
  const dt = last ? Math.min(50, Math.max(1, at - last)) : 16
  if (flying) {
    flying.from ||= at
    const k = (at - flying.from) / flying.path.ms
    cam.value = flying.path.at(clamp(k, 0, 1))
    if (k >= 1) {
      flying = null
      if (unseen && unseen === focused.value) reveal(unseen)
      unseen = null
    }
  } else if (goal) {
    const left = Math.log(goal.s / cam.value.s)
    const by = calm.matches || Math.abs(left) < 0.002 ? left : left * (1 - Math.exp(-dt / 70))
    cam.value = drift(zoomAt(cam.value, view.value, goal.x, goal.y, cam.value.s * Math.exp(by)), goal.x, goal.y, by)
    if (by === left) goal = null
    notice()
  }
  if (flying || goal) {
    last = at
    frame = requestAnimationFrame(step)
  }
}

function fly(id: string | null, jump = false) {
  looking = id
  settled = true
  goal = null
  const to = fit(boxOf(id), view.value)
  if (jump || calm.matches) {
    flying = null
    cam.value = to
    return
  }
  flying = { path: flight(cam.value, to, view.value.w), from: 0 }
  run()
}

// under is the deepest card at a point of the window that ok accepts.
function under(x: number, y: number, ok: (r: Box) => boolean): Placed | null {
  let best: Placed | null = null
  for (const p of props.layout.placed.values()) {
    if (best && p.depth <= best.depth) continue
    if (p.inside && boxOf(p.inside).w * cam.value.s < openFrom) continue
    const r = onScreen(p.box, cam.value, view.value)
    if (x >= r.x && x <= r.x + r.w && y >= r.y && y <= r.y + r.h && ok(r)) best = p
  }
  return best
}

// notice finds the card the window is on after a zoom or a drag: the deepest
// one in the middle that takes most of it.
function notice() {
  settled = false
  const v = view.value
  const w = v.w - v.left - v.right
  const h = v.h - v.top - v.bottom
  const whole = cam.value.s < fit(props.layout.all, v).s * 1.03
  const id = whole ? null : (under(v.left + w / 2, v.top + h / 2, (r) => r.w > w * 0.6 || r.h > h * 0.6)?.card.id ?? null)
  if (id === looking) return
  looking = id
  emit('look')
}

// drift lets the card one zooms into come to the middle, so one need not aim.
function drift(c: Cam, x: number, y: number, by: number): Cam {
  const v = view.value
  let target: Box | null = null
  if (by > 0) {
    const p = under(x, y, (r) => r.w > v.w * 0.2)
    if (p && c.s < fit(p.box, v).s * 1.1) target = p.box
  } else if (c.s < fit(props.layout.all, v).s * 2) target = props.layout.all
  if (!target) return c
  const to = fit(target, v)
  const r = onScreen(target, c, v)
  const k = 1 - Math.exp(-2.4 * Math.abs(by))
  let dx = ((v.left - v.right) / 2 + v.w / 2 - r.x - r.w / 2) * k
  let dy = ((v.top - v.bottom) / 2 + v.h / 2 - r.y - r.h / 2) * k
  // The pointer stays on the card.
  if (by > 0 && to.s > 0) {
    dx = clamp(dx, x - r.x - r.w * 0.96, x - r.x - r.w * 0.04)
    dy = clamp(dy, y - r.y - r.h * 0.96, y - r.y - r.h * 0.04)
  }
  return { ...c, x: c.x - dx / c.s, y: c.y - dy / c.s }
}

// bounded keeps the scale between the whole map and the card at the point.
function bounded(s: number, x: number, y: number): number {
  const v = view.value
  const p = under(x, y, (r) => r.w > 24)
  const holds = !p || p.card.kind === 'milestone' || p.card.kind === 'queue'
  const max = p ? fit(p.box, v).s * (holds ? 5 : 1.15) : fit(props.layout.all, v).s * 12
  return clamp(s, fit(props.layout.all, v).s * 0.8, Math.max(max, cam.value.s))
}

function zoom(by: number, x = view.value.w / 2, y = view.value.h / 2) {
  flying = null
  goal = { s: bounded((goal?.s ?? cam.value.s) * Math.exp(by), x, y), x, y }
  run()
}
function move(dx: number, dy: number) {
  flying = goal = null
  cam.value = { ...cam.value, x: cam.value.x - dx / cam.value.s, y: cam.value.y - dy / cam.value.s }
  notice()
}
function go(id: string | null) {
  fly(id)
  emit('open', id)
}
// out goes one level up: from an issue to its milestone, else to the whole map.
const out = () => go(looking ? (props.layout.placed.get(looking)?.inside ?? null) : null)
// follow keeps a card where it is in the window while its place changes from
// was to now.
function follow(was: Box, now: Box) {
  if (was.x === now.x && was.y === now.y && was.w === now.w) return
  if (flying) return fly(looking)
  const k = now.w / was.w
  const c = cam.value
  cam.value = { x: now.x + (c.x - was.x) * k, y: now.y + (c.y - was.y) * k, s: c.s / k }
  if (goal) goal.s /= k
}
// reveal moves the map so that a card the keyboard is on shows whole.
function reveal(id: string) {
  const v = view.value
  const r = onScreen(boxOf(id), cam.value, v)
  const by = (at: number, size: number, from: number, to: number) => (size > to - from ? 0 : clamp(at, from, to - size) - at)
  const [dx, dy] = [by(r.x, r.w, v.left, v.w - v.right), by(r.y, r.h, v.top, v.h - v.bottom)]
  if (Math.abs(dx) > 1 || Math.abs(dy) > 1) move(dx, dy)
}

function onWheel(e: WheelEvent) {
  e.preventDefault()
  const unit = e.deltaMode === 1 ? 18 : e.deltaMode === 2 ? view.value.h : 1
  const dx = e.deltaX * unit
  const dy = e.deltaY * unit
  // Sideways moves; a pinch on a trackpad comes as a wheel with ctrlKey.
  if (!e.ctrlKey && (e.shiftKey || Math.abs(dx) > Math.abs(dy) * 1.4)) return move(-(dx || dy), 0)
  const r = stage.value!.getBoundingClientRect()
  zoom(-clamp(dy, -140, 140) * (e.ctrlKey ? 0.011 : 0.0021), e.clientX - r.left, e.clientY - r.top)
}

// Fingers and the mouse. moved tells a drag from a click.
const pointers = new Map<number, { x: number; y: number }>()
let moved = 0
let spread = 0
const dragging = ref(false)
function onDown(e: PointerEvent) {
  // Ctrl and a click open the menu on a Mac, and no pointerup comes.
  if (e.button || e.ctrlKey) return
  // The first finger down: one still noted went up where no event came, since
  // a zoom took away the button it was on.
  if (e.isPrimary) pointers.clear()
  if (!pointers.size) moved = 0
  pointers.set(e.pointerId, { x: e.clientX, y: e.clientY })
  spread = 0
  flying = goal = null
}
function onMove(e: PointerEvent) {
  const p = pointers.get(e.pointerId)
  if (!p) return
  // The button went up where no event of it came.
  if (e.pointerType === 'mouse' && !(e.buttons & 1)) return onUp(e)
  const dx = e.clientX - p.x
  const dy = e.clientY - p.y
  // Up to there dx and dy count from where the pointer went down.
  moved = Math.max(moved, Math.abs(dx) + Math.abs(dy))
  if (moved < 6 && pointers.size === 1) return
  pointers.set(e.pointerId, { x: e.clientX, y: e.clientY })
  dragging.value = true
  if (pointers.size === 1) return move(dx, dy)
  const [a, b] = [...pointers.values()] as [{ x: number; y: number }, { x: number; y: number }]
  const d = Math.hypot(a.x - b.x, a.y - b.y)
  const r = stage.value!.getBoundingClientRect()
  const [x, y] = [(a.x + b.x) / 2 - r.left, (a.y + b.y) / 2 - r.top]
  if (spread) cam.value = zoomAt(cam.value, view.value, x, y, bounded((cam.value.s * d) / spread, x, y))
  spread = d
  moved = 99
  move(dx / 2, dy / 2)
}
function onUp(e: PointerEvent) {
  pointers.delete(e.pointerId)
  spread = 0
  if (!pointers.size) dragging.value = false
}
// The end of a drag is no click on the card below it.
function onClickCapture(e: MouseEvent) {
  const drag = moved >= 6
  moved = 0
  // Enter on a card is a click without a pointer (detail 0).
  if (!drag || !e.detail) return
  e.preventDefault()
  e.stopPropagation()
}

// Keys: arrows go to the next card that way, + - 0 zoom, Escape goes out.
function onKey(e: KeyboardEvent) {
  if (e.metaKey || e.ctrlKey || e.altKey || e.defaultPrevented || textEntry(e.target)) return
  if ((e.target as Element | null)?.closest?.('[role=dialog],[role=menu]')) return
  if (e.key === 'Escape') out()
  else if (e.key === '+' || e.key === '=') zoom(0.5)
  else if (e.key === '-') zoom(-0.5)
  else if (e.key === '0') go(null)
  else if (e.key.startsWith('Arrow')) {
    const from = focused.value ?? looking
    const next = neighbour(from, e.key)
    if (!next) return
    stage.value?.querySelector<HTMLElement>(`[data-map-card="${CSS.escape(next)}"] [data-map-link]`)?.focus({ preventScroll: true })
  } else return
  e.preventDefault()
}
// neighbour is the closest card in a key's direction. The issues of a
// milestone count only once the window is on it.
function neighbour(from: string | null, key: string): string | null {
  const room = looking && (props.layout.placed.get(looking)?.inside ?? looking)
  const here = from ? onScreen(boxOf(from), cam.value, view.value) : { x: 0, y: 0, w: 0, h: 0 }
  const mid = (r: Box) => [r.x + r.w / 2, r.y + r.h / 2] as const
  const [hx, hy] = mid(here)
  let best: string | null = null
  let least = Infinity
  for (const s of shown.value) {
    if (s.id === from || !s.step || (s.placed.inside && s.placed.inside !== room)) continue
    const [x, y] = mid(s.r)
    const [dx, dy] = [x - hx, y - hy]
    const along = key === 'ArrowRight' ? dx : key === 'ArrowLeft' ? -dx : key === 'ArrowDown' ? dy : -dy
    const off = Math.abs(key === 'ArrowRight' || key === 'ArrowLeft' ? dy : dx)
    if (along <= 1 || off > along * 2) continue
    if (along + off * 2 < least) [best, least] = [s.id, along + off * 2]
  }
  return best
}

const hovered = ref<string | null>(null)
const focused = ref<string | null>(null)
function idAt(e: Event): string | null {
  return (e.target as Element | null)?.closest?.<HTMLElement>('[data-map-card]')?.dataset.mapCard ?? null
}
// unseen got the focus during a flight; left had it when the window lost it,
// and gets it back with the window.
let unseen: string | null = null
let left: string | null = null
function onFocus(e: FocusEvent) {
  const id = idAt(e)
  const back = id === left
  focused.value = id
  left = null
  if (!id || back || !(e.target as Element).matches(':focus-visible')) return
  if (flying) unseen = id
  else reveal(id)
}
function onBlur() {
  left = document.hasFocus() ? null : focused.value
  focused.value = null
}
function onHover(e: PointerEvent) {
  if (e.pointerType === 'mouse' && !dragging.value) hovered.value = idAt(e)
}

// order is the reading order of the cards: row by row, each with what is in it.
const order = computed(() => {
  const all = [...props.layout.placed.values()]
  const byRow = (a: Placed, b: Placed) => Math.round((a.box.y - b.box.y) / (a.inside ? a.box.h / 2 : 90)) || a.box.x - b.box.x
  const kids = new Map<string, Placed[]>()
  for (const p of all) if (p.inside) kids.set(p.inside, [...(kids.get(p.inside) ?? []), p])
  return all.filter((p) => !p.inside).sort(byRow).flatMap((p) => [p, ...(kids.get(p.card.id) ?? []).sort(byRow)])
})
// holding are the milestones and queues with their issues in them.
const holding = computed(() => new Set([...props.layout.placed.values()].flatMap((p) => p.inside ?? [])))
// marked are the cards around one that needs an owner.
const marked = computed(() => {
  const out = new Set<string>()
  for (const p of props.layout.placed.values()) {
    if (p.card.needs?.length) for (let up = p.card.parent; up; up = props.layout.placed.get(up)?.card.parent) out.add(up)
  }
  return out
})

const shown = computed(() => {
  const v = view.value
  if (!v.w) return []
  return order.value.flatMap((p) => {
    if (p.inside && boxOf(p.inside).w * cam.value.s < openFrom) return []
    const r = onScreen(p.box, cam.value, v)
    if (!visible(r, v) || r.w < 3) return []
    const s = stepOf(r.w)
    const holds = holding.value.has(p.card.id)
    return {
      id: p.card.id,
      placed: p,
      r,
      step: s,
      style: {
        transform: `translate(${r.x.toFixed(1)}px, ${r.y.toFixed(1)}px)`,
        width: `${r.w.toFixed(1)}px`,
        height: `${r.h.toFixed(1)}px`,
        '--k': faceScale(s, r.w).toFixed(3),
        '--head': holds && s > 1 ? String(headShare) : '1',
      },
    }
  })
})
// open is the milestone the window is on or in: its thin lines show.
const open = computed(() => {
  void cam.value
  const big = shown.value.filter((s) => (s.placed.card.kind === 'milestone' || s.placed.card.kind === 'queue') && s.r.w > view.value.w * 0.5)
  return big[0]?.id ?? null
})
function screenBox(id: string): Box | null {
  const p = props.layout.placed.get(id)
  return p ? onScreen(p.box, cam.value, view.value) : null
}
const lines = computed(() => linesOf(props.links, props.layout, screenBox, view.value, hovered.value ?? focused.value, open.value))
const lineClass = {
  owns: 'stroke-(--text-3) [stroke-linecap:round]',
  on: 'stroke-(--tone-progress-fg) [stroke-dasharray:1_6] [stroke-linecap:round]',
  belongs: 'stroke-(--text-3)',
  waitsFor: 'stroke-(--border-strong)',
  next: 'stroke-(--border-strong)',
  companion: 'stroke-(--border-strong)',
}
const lineWidth = { owns: 5, on: 2.5, belongs: 1.75, waitsFor: 1.25, next: 1.25, companion: 1.25 }

// land goes to the card in the address, or to the one around it once it is
// gone, and then the address follows.
function land(jump = false) {
  fly(props.at, jump)
  if (props.layout.placed.size && props.at !== props.asked) emit('look')
}
// The address: a card it names, unless the window is already on it. at alone
// changes when a card is gone, and then the camera stays.
watch(
  () => props.asked,
  () => {
    if (props.at !== looking) land()
  },
)
// The first cards; a card that is gone or has another place while the window
// is on it; and the whole map grown while all of it shows. Else the camera
// stays where it is.
watch(
  () => props.layout,
  (l, old) => {
    if (!old.placed.size && l.placed.size) return land(true)
    const [was, now] = looking ? [old.placed.get(looking), l.placed.get(looking)] : []
    if (looking && !now) {
      // With nothing else in the window, on to the card it belonged to.
      flying = goal = null
      const up = was?.card.parent ?? null
      if (shown.value.length) notice()
      else {
        fly(up && l.placed.has(up) ? up : null)
        emit('look')
      }
    } else if (was && now) follow(was.box, now.box)
    else if (settled && !looking && (['x', 'y', 'w', 'h'] as const).some((k) => l.all[k] !== old.all[k])) fly(null)
    if (focused.value && !l.placed.has(focused.value)) focused.value = null
    if (hovered.value && !l.placed.has(hovered.value)) hovered.value = null
  },
)
watch(view, (v, old) => {
  if (!v.w) return
  if (!old.w || settled) fly(old.w ? looking : props.at, true)
})

let watcher: ResizeObserver | undefined
onMounted(() => {
  const el = stage.value!
  watcher = new ResizeObserver(() => (size.value = { w: el.clientWidth, h: el.clientHeight }))
  watcher.observe(el)
  // Not passive: the page must not scroll or zoom.
  el.addEventListener('wheel', onWheel, { passive: false })
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
  window.addEventListener('pointercancel', onUp)
  window.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => {
  watcher?.disconnect()
  cancelAnimationFrame(frame)
  window.removeEventListener('pointermove', onMove)
  window.removeEventListener('pointerup', onUp)
  window.removeEventListener('pointercancel', onUp)
  window.removeEventListener('keydown', onKey)
})
defineExpose({ go, looking: () => looking })
const cardOf = (id: string) => props.layout.placed.get(id)?.card
const mine = (id: string) => !!hovered.value && inside(id, hovered.value, props.layout)
</script>

<template>
  <div
    ref="stage"
    data-map-canvas
    class="relative isolate touch-none overflow-clip bg-(--surface-2) select-none **:touch-none"
    :class="dragging ? 'cursor-grabbing' : 'cursor-grab'"
    @pointerdown="onDown"
    @pointerover="onHover"
    @pointerleave="hovered = null"
    @focusin="onFocus"
    @focusout="onBlur"
    @click.capture="onClickCapture"
    @click.self="out"
    @dragstart.prevent
  >
    <!-- A project's lines run below the cards, the others over a milestone and below its issues. -->
    <svg v-for="over in [false, true]" :key="String(over)" class="pointer-events-none absolute inset-0 size-full" :class="over ? 'z-3' : 'z-0'" aria-hidden="true">
      <g v-for="l in lines.filter((x) => (x.kind !== 'owns' && x.kind !== 'next') === over)" :key="l.key" :class="lineClass[l.kind]" :data-map-line="l.kind">
        <path :d="l.path" fill="none" :stroke-width="lineWidth[l.kind] * (l.mine ? 1.5 : 1)" :stroke-dasharray="l.plan ? '2 9' : undefined" />
        <path v-if="l.tip" :d="l.tip" fill="var(--border-strong)" stroke="none" />
      </g>
    </svg>
    <MapCardView
      v-for="s in shown"
      :key="s.id"
      :card="s.placed.card"
      :step="s.step"
      :now="now"
      :holds="holding.has(s.id)"
      :round="isRound(s.placed.card)"
      :connected="s.step === 4 ? connections(s.id, links, cardOf) : []"
      :current="at === s.id"
      :marked="marked.has(s.id)"
      :hot="mine(s.id)"
      :style="s.style"
      :class="s.placed.depth ? 'z-5' : 'z-1'"
      :data-map-card="s.id"
      @open="fly"
    />
  </div>
</template>
