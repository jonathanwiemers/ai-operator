<script setup lang="ts">
// The live map's canvas (docs/contributing/web-ui.md, "Live map"): the cards
// of a layout, the lines between them, and the camera. The wheel and two
// fingers zoom, dragging moves, a click on a card flies to it. The page does
// not scroll here. Every card is a link to /map?at=<id>, so a click, Enter, a
// new tab and Back work as everywhere.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, nextTick, onBeforeUnmount, onMounted, provide, ref, shallowReactive, shallowRef, toRef, useTemplateRef, watch } from 'vue'
import { circleSize, clamp, counts, fit, fitSheet, flight, largeReads, onScreen, onwardTo, opens, readingWidth, rowReads, slid, stepOf, target, visible, workWidth, zoomAt, type Box, type Cam, type Flight, type Step, type View } from '../map/camera'
import { insideKey } from '../map/address'
import { clearOf, linesOf, lostOf, ownersOf } from '../map/lines'
import { nearest } from '../map/mapStore'
import { barOf, connections, type Segment } from '../map/describe'
import { doneCounts, type Parts } from '../map/atWork'
import { endKey, flyKey, hideCut, markSize, papersKey, type Room } from '../map/face'
import MapCardView from '../map/MapCardView.vue'
import MapNote from '../map/MapNote.vue'
import { endOf, pushed, spend } from '../map/pages'
import { onShelf, type AnyCard } from '../map/past'
import { isRound, leastsOf, type Layout, type Placed } from '../map/places'
import type { MapLink } from '../generated/views'
import type { Focus } from '../map/panelState'
import { textEntry } from '../textEntry'

const props = defineProps<{
  layout: Layout
  links: MapLink[]
  // parts is what each issue at work took in (atWork.ts).
  parts?: Map<string, Parts>
  now: number
  // asked is the card in the address, null for the whole map; at is that card,
  // or the closest one around it once it is gone.
  asked: string | null
  at: string | null
  // inside is the project whose map this is, null for the whole one.
  inside: string | null
  // covered is what lies over the canvas on each side, in pixels, and most what
  // lies over its bottom with a card in view that holds no others.
  covered: Pick<View, 'top' | 'bottom'> & Partial<Pick<View, 'right'>> & { most: number }
  // still: the owner writes beside the map, so no change of it moves the camera.
  still?: boolean
  // off: a page lies over the map, which takes no key and waits.
  off?: boolean
}>()
// look: zooming led to another card, or to the whole map, see looking().
// open: a key or a click led there. act: the owner clicked what needs them, or
// Talk, and focus says where the panel takes the focus. enter: one goes on into a
// card that is as large as it gets, to its page or to the map of a project, or opens or
// closes a month. leave: one goes out of the map of a project. fold: one folds the merged
// issues of a milestone, or unfolds them. again: the past of a project is asked for anew.
const emit = defineEmits<{ look: []; open: [id: string | null]; act: [id: string, focus: Focus, need?: string]; enter: [id: string]; leave: []; fold: [milestone: string]; again: [] }>()

const stage = useTemplateRef<HTMLElement>('stage')
const size = ref({ w: 0, h: 0 })
const view = computed<View>(() => ({ ...size.value, left: 16, right: 16, ...props.covered }))
const cam = shallowRef<Cam>({ x: 0, y: 0, s: 1 })
const boxOf = (id: string | null): Box => (id && props.layout.placed.get(id)?.box) || props.layout.all
const calm = window.matchMedia('(prefers-reduced-motion: reduce)')

// papers are the heights of the papers in the cards, in pixels (MapPaper.vue):
// a card is only as high as what it says.
const papers = shallowReactive(new Map<string, number>())
const papersOf = new Map<Element, string>()
// roomThen is the room each was laid out for when its height was taken.
const roomThen = new Map<string, Room | undefined>()
const measure = new ResizeObserver((all) => {
  for (const e of all) {
    const id = papersOf.get(e.target)
    hideCut(e.target as HTMLElement)
    // The edge of the card lies around its paper.
    if (id) {
      roomThen.set(id, rooms.get(id))
      papers.set(id, e.borderBoxSize[0]!.blockSize + 2)
    }
  }
  if (centring) centre()
})
provide(papersKey, {
  add: (el, id) => {
    papersOf.set(el, id)
    measure.observe(el)
  },
  drop: (el, id) => {
    papersOf.delete(el)
    measure.unobserve(el)
    if (![...papersOf.values()].includes(id)) papers.delete(id)
  },
})
// drawn is what one sees of a card whose place is r in the window.
function drawn(p: Placed, r: Box): Box {
  if (onShelf(p.card)) return r
  if (isRound(p.card)) {
    const d = Math.min(r.w, circleSize[p.form === 'agent' ? 'agent' : 'pipeline'])
    return { x: r.x + (r.w - d) / 2, y: r.y + (r.h - d) / 2, w: d, h: d }
  }
  if ((p.form === 'tile' || p.form === 'project') && small(r.w)) {
    const h = Math.min(r.h, line.value * tileMost[p.form])
    return { ...r, y: r.y + (r.h - h) / 2, h }
  }
  if (asMark(p)) {
    const d = Math.min(r.w, r.h, line.value * markSize)
    return { x: r.x + (r.w - d) / 2, y: r.y + (r.h - d) / 2, w: d, h: d }
  }
  if (p.form === 'tag' && small(r.w)) return { ...r, h: Math.min(r.h, line.value * tileMost.tag) }
  const h = papers.get(p.card.id)
  const up = p.card.id === lifted.value || p.card.id === leaving.value
  // A paper that fills the room it was laid out for fills the place on the way
  // too: else its card would grow only when the zoom rests. So does the card one comes to
  // read, until its paper has the height of its new room.
  const [now, then] = [rooms.get(p.card.id), roomThen.get(p.card.id)]
  const full = h !== undefined && (!up || then !== now) && h > ((up ? then : now)?.h ?? Infinity) + 1.5
  return h === undefined || (full && h < r.h) || (h >= r.h && !up) ? r : { ...r, h }
}
// lifted is the card one reads, which may need more room than its place has:
// among many others that is low. Its paper then lies over what is below it.
const lifted = computed(() => {
  const p = looking.value ? props.layout.placed.get(looking.value) : undefined
  return p && !holds(p.card.id) && !isRound(p.card) && !onShelf(p.card) ? p.card.id : null
})
// leaving is the card one read until now, while the camera flies on from it. It keeps
// what it says until then.
const leaving = shallowRef<string | null>(null)
// holds: a milestone or queue with its issues in it.
const holds = (id: string) => leasts.value.has(id)
// headOf is the height of the text on top of it, as a part of its width.
const headOf = (id: string) => props.layout.stands.get(id)?.head ?? props.layout.head
// away: not drawn. The milestone it lies in is too narrow to show it, or the
// issues in it are too small to read, and MapMerged stands for the merged ones.
// While its large cards are too small, the milestone names them itself.
const opened = (id: string) => {
  const work = props.layout.stands.get(id)?.work
  return opens(boxOf(id).w * cam.value.s, headOf(id), line.value) && (!work || largeReads(work, cam.value.s, line.value))
}
const reads = (row: Box, s = cam.value.s) => rowReads(row, s, line.value)
const unread = (p: Placed, s = cam.value.s) => !!p.reads && !reads(p.reads, s)
// asMark: the text of the releases in a milestone does not fit yet, so each is a
// diamond in its place. The whole name needs 0.41 of a line a letter, and the
// diamond before it where there is a single row.
function asMark(p: Placed, s = cam.value.s) {
  const tag = p.form === 'tag' && props.layout.stands.get(p.inside ?? '')?.tag
  return !!tag && (!reads(tag, s) || tag.w * s < line.value * (tag.letters * 0.41 + (tag.h * s < line.value * 2 ? 1.6 : 0.6)))
}
const away = (p: Placed) => !!p.inside && (!opened(p.inside) || unread(p))
const mergedIn = (id: string) => {
  const all = props.layout.stands.get(id)
  return all?.merged.length && all.row && opened(id) && !reads(all.row) ? all : undefined
}
// foldOf is the line of a milestone that stands for its merged issues, as a button,
// once one can read it.
function foldOf(id: string) {
  const { fold, merged } = props.layout.stands.get(id) ?? {}
  if (!fold || !opened(id) || !reads(fold.box)) return undefined
  const [now, m] = [placeOf(props.layout.placed.get(id)!), boxOf(id)]
  const r = onScreen({ ...fold.box, x: fold.box.x + now.x - m.x, y: fold.box.y + now.y - m.y }, cam.value, view.value)
  // Below the bar on top it is no target.
  const covered = r.y + r.h - view.value.top + 16 < target || r.y > view.value.h - view.value.bottom
  return { open: fold.open, covered, says: doneCounts(merged!).map((c) => `${c.n} ${c.word}`).join(', '), style: { transform: `translate(${r.x.toFixed(1)}px, ${r.y.toFixed(1)}px)`, width: `${r.w.toFixed(1)}px`, height: `${r.h.toFixed(1)}px` } }
}
// small: a tile of this width says its number, its name and one line.
const small = (w: number) => stepOf(w) < 3
// tileMost is how high it gets, in lines of text: it has no more to say.
const tileMost = { tile: 8, project: 4.2, tag: 3 }

// free is the height that nothing covers.
const free = computed(() => view.value.h - view.value.top - view.value.bottom)
// clear is that height with a card in view that one reads, and middle the point
// where it stands. They do not depend on the card in view: else a bar that gets
// higher with it moves the middle to another card.
const clear = computed(() => view.value.h - view.value.top - props.covered.most)
const middle = computed(() => ({ x: (view.value.w + view.value.left - view.value.right) / 2, y: view.value.top + clear.value / 2 }))
const leasts = computed(() => leastsOf(props.layout, line.value))
// shelved: this is the map of a project, whose past makes it much higher than wide. All of
// it then takes the width and starts at the top: one drags to the rest. whole is that
// camera, and live the layout without the past, which has no lines.
const shelved = computed(() => !!props.layout.notes)
const whole = computed(() => (shelved.value ? fitSheet(props.layout.all, view.value, 1, true) : fit(props.layout.all, view.value)))
const live = computed<Layout>(() => (shelved.value ? { ...props.layout, placed: new Map([...props.layout.placed].filter(([, p]) => !onShelf(p.card))) } : props.layout))

// camTo is the camera that shows a card, null for the whole map. A card that
// holds no others is not made wider than one reads, and its paper is what
// stands in the middle, or starts at the top when it is higher than the window.
// sheetOf is that of a milestone.
const sheetOf = (p: Placed) => fitSheet(p.box, view.value, leasts.value.get(p.card.id)!, props.layout.tall)
function camTo(id: string | null): Cam {
  const v = view.value
  const p = id ? props.layout.placed.get(id) : undefined
  if (!p) return whole.value
  // A line of the past gets no larger: it comes to the middle, as far as there is map
  // above it.
  if (onShelf(p.card)) return { ...whole.value, y: Math.max(whole.value.y, p.box.y + p.box.h / 2 + (v.h / 2 - middle.value.y) / whole.value.s) }
  if (holds(p.card.id)) {
    const c = sheetOf(p)
    // The card one comes back from stays in the window.
    const from = back ? props.layout.placed.get(back) : undefined
    if (from?.inside !== p.card.id) return c
    const r = onScreen(from.box, c, v)
    return { ...c, y: c.y + Math.max(0, r.y + r.h + 12 - (v.h - v.bottom)) / c.s }
  }
  // Its paper is never higher than what it says, so its place does not count.
  const around = p.form === 'work' && props.layout.placed.get(p.inside!)
  const most = around ? Math.max(workWidth, p.box.w * sheetOf(around).s) : readingWidth
  const c = fit(isRound(p.card) ? p.box : { ...p.box, y: p.box.y + p.box.h / 2, h: 0 }, v, most)
  const r = drawn(p, onScreen(p.box, c, v))
  return { ...c, y: c.y + (r.y - v.top - Math.max(0, clear.value - r.h) / 2) / c.s }
}
// back is the card in a milestone from which one went out to it.
let back: string | null = null

// looking is the card the window is on, also while the camera still flies there.
const looking = shallowRef<string | null>(null)
// centring: the camera goes to looking, whose paper may still change its height
// on the way.
let centring = false
// settled: the camera shows looking exactly, so a new size of the window keeps it.
let settled = true
// strayed: one dragged away from it, or it grew out of the window. A click then
// brings it back first.
let strayed = false

// from is the time of the flight's first frame, 0 before it.
let flying: { path: Flight; from: number; to: Cam } | null = null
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
      leaving.value = null
      centring = false
      if (unseen && unseen === focused.value) reveal(unseen)
      unseen = null
    }
  } else if (goal) {
    const left = Math.log(goal.s / cam.value.s)
    const by = calm.matches || Math.abs(left) < 0.002 ? left : left * (1 - Math.exp(-dt / 70))
    cam.value = drift(zoomAt(cam.value, view.value, goal.x, goal.y, cam.value.s * Math.exp(by)), goal.x, goal.y, by)
    notice(goal, by < 0)
    if (by === left) goal = null
  }
  if (slide.value) {
    const { from, start } = slide.value
    const k = start ? clamp((at - start) / 300, 0, 1) : 0
    slide.value = k < 1 ? { from, start: start || at, k } : null
  }
  if (flying || goal || slide.value) {
    last = at
    frame = requestAnimationFrame(step)
  } else rest()
}

// resting: the zoom stands still, so the texts are laid out for the room they
// have now.
const resting = ref(true)
let restSoon = 0
function rest() {
  window.clearTimeout(restSoon)
  restSoon = window.setTimeout(() => {
    resting.value = true
    leaving.value = null
  }, 80)
}
function stir() {
  window.clearTimeout(restSoon)
  resting.value = false
}

// slide moves the cards from their old places to their new ones.
const slide = shallowRef<{ from: Map<string, Box>; start: number; k: number } | null>(null)
function placeOf(p: Placed): Box {
  const was = slide.value?.from.get(p.card.id)
  return was ? slid(was, p.box, slide.value!.k) : p.box
}

function fly(id: string | null, jump = false) {
  if (id !== looking.value) back = looking.value
  const from = lifted.value
  looking.value = id
  settled = true
  strayed = false
  goal = null
  const to = camTo(id)
  centring = !!id && !holds(id)
  if (jump || calm.matches) {
    flying = leaving.value = null
    cam.value = to
    resting.value = true
    return
  }
  leaving.value = from
  stir()
  flying = { path: flight(cam.value, to, view.value.w), from: 0, to }
  run()
}
provide(flyKey, (id) => fly(id))
provide(endKey, (card) => endOf(card, cardOf, props.links, props.inside))
provide(insideKey, toRef(props, 'inside'))
// centre goes on to the middle of the paper, once its height is known: a turn
// of the flight, or at once without one.
function centre() {
  const to = camTo(looking.value)
  if (!flying) {
    centring = false
    if (settled) cam.value = to
    return
  }
  const [path, by, now] = [flying.path, to.y - flying.to.y, (last - flying.from) / flying.path.ms]
  if (Math.abs(by) * to.s < 0.5 || !flying.from) return
  const from = clamp(now, 0, 0.9)
  flying.to = to
  flying.path = {
    ms: path.ms,
    at: (k) => {
      const c = path.at(k)
      const e = clamp((k - from) / (1 - from), 0, 1)
      return { ...c, y: c.y + by * e * e * (3 - 2 * e) }
    },
  }
}

// under is the deepest card at a point of the window that ok accepts.
// The one that is lifted lies over the others. A card counts in all its place,
// also below a paper that is lower: one zooms in there, and the paper goes up.
function under(x: number, y: number, ok: (r: Box, p: Placed) => boolean): Placed | null {
  let best: Placed | null = null
  const hit = (p: Placed) => {
    const r = onScreen(p.box, cam.value, view.value)
    return x >= r.x && x <= r.x + r.w && y >= r.y && y <= r.y + Math.max(r.h, drawn(p, r).h) && ok(r, p)
  }
  const up = lifted.value ? props.layout.placed.get(lifted.value) : undefined
  if (up && hit(up)) return up
  for (const p of props.layout.placed.values()) {
    if (best && p.depth <= best.depth) continue
    if (away(p)) continue
    if (hit(p)) best = p
  }
  return best
}

// notice finds the card the window is on after a zoom or a drag: the deepest
// one at the point one zooms at that is most of the size one flies to, or in the
// middle when one drags or that point is on no such card in a milestone. Zooming
// out leads from a card in a milestone to no other one of it.
function notice(point = middle.value, out = false) {
  settled = centring = false
  leaving.value = null
  const v = view.value
  const { s } = cam.value
  const here = looking.value ? props.layout.placed.get(looking.value) : undefined
  // One milestone alone may be as wide as the whole map: then one leaves it by
  // zooming out, not by a drag.
  const all = whole.value.s
  // That of a project gets no smaller than it is whole.
  const zoomedOut = s < all * (!shelved.value && here && camTo(here.card.id).s < all * 1.1 ? 0.97 : 1.03)
  // An issue counts once its milestone does not fit any more, once one has zoomed in
  // on it as far as that goes, or as long as the window was on it.
  const zoomed = point !== middle.value && !out
  const near = (p: Placed) => (p.inside ? counts(s, camTo(p.card.id).s, camTo(p.inside).s, { zoomed, on: p.card.id === looking.value }) : s > camTo(p.card.id).s * 0.6)
  const at = ({ x, y }: { x: number; y: number }) => (zoomedOut ? null : (under(x, y, (_, p) => !onShelf(p.card) && near(p))?.card.id ?? null))
  let id = at(point)
  // A card at that point that is still too small keeps those in the middle out:
  // one is on the way to it.
  const on = id ? null : under(point.x, point.y, () => true)?.card.id
  if (id ? holds(id) : !on || holds(on)) id = at(middle.value) ?? id
  if (out && !zoomedOut && here?.inside && near(here)) id = here.card.id
  // Nor does it bring one of a milestone into view that was not.
  else if (out && id && id !== looking.value) id = props.layout.placed.get(id)!.inside ?? id
  // A milestone starts at the top and may end above the middle: it counts as
  // long as half of it, or half a window of it, shows.
  if (!zoomedOut && !id && here && holds(here.card.id) && near(here)) {
    const r = onScreen(here.box, cam.value, v)
    const part = (from: number, size: number, start: number, end: number) => (Math.min(from + size, end) - Math.max(from, start)) / Math.min(size, end - start)
    if (part(r.x, r.w, v.left, v.w - v.right) > 0.5 && part(r.y, r.h, v.top, v.h - v.bottom) > 0.5) id = here.card.id
  }
  // A line of the past stays the one in view as long as one sees it.
  if (!id && here && onShelf(here.card) && visible(onScreen(here.box, cam.value, v), v)) return
  if (id === looking.value) return
  looking.value = id
  emit('look')
}

// drift lets the card one zooms into come to the middle, so one need not aim.
function drift(c: Cam, x: number, y: number, by: number): Cam {
  const v = view.value
  let r: Box | null = null
  // high: it does not fit, so it starts at the top.
  let high = false
  let to = v.top + free.value / 2
  if (by > 0) {
    const p = under(x, y, (r, p) => r.w > v.w * 0.2 && !onShelf(p.card))
    // As long as it grows: a text gets no higher with its card, so the pointer
    // would come off it.
    if (p && c.s < camTo(p.card.id).s * (holds(p.card.id) ? 1.1 : 1.2)) {
      r = drawn(p, onScreen(p.box, c, v))
      if (!holds(p.card.id)) to = middle.value.y
      high = r.h > (to - v.top) * 2 || (props.layout.tall && holds(p.card.id))
    }
  } else if (c.s < whole.value.s * 2) {
    r = onScreen(props.layout.all, c, v)
    high = shelved.value
  }
  if (!r) return c
  // That of a project is in its place once it is whole.
  const k = Math.max(1 - Math.exp(-2.4 * Math.abs(by)), shelved.value && by < 0 ? 1 - (c.s / whole.value.s - 1) / 0.5 : 0)
  let dx = ((v.left - v.right) / 2 + v.w / 2 - r.x - r.w / 2) * k
  let dy = (high ? (r.y > v.top || r.y + r.h < v.h - v.bottom ? v.top - r.y : 0) : to - r.y - r.h / 2) * k
  // The pointer stays on the card, also when its text takes fewer rows as it gets
  // wider.
  if (by > 0) {
    dx = clamp(dx, x - r.x - r.w * 0.96, x - r.x - r.w * 0.04)
    dy = clamp(dy, y - r.y - r.h * 0.85, y - r.y - r.h * 0.04)
  }
  return { ...c, x: c.x - dx / c.s, y: c.y - dy / c.s }
}

// stands: the camera is not on its way.
const stands = () => !flying && !(goal && Math.abs(Math.log(goal.s / cam.value.s)) > 0.02)
// ended: the window is on the card, which is as large as it gets, or this is a line of the
// past, which gets no larger. From there one goes on into its page, or into the map of a
// project.
function ended(id: string | null | undefined): id is string {
  const card = id ? cardOf(id) : undefined
  if (!card || !stands() || !endOf(card, cardOf, props.links, props.inside)) return false
  if (onShelf(card)) return true
  const k = cam.value.s / camTo(id!).s
  return id === looking.value && k > 0.97 && k < 1.06
}
// stay makes a line of the past the card in view, where it is.
function stay(id: string) {
  looking.value = id
  settled = false
  strayed = true
}
// into goes on there.
function into(id: string) {
  if (onShelf(cardOf(id)!)) stay(id)
  emit('enter', id)
}
// wide: all of the map of a project shows from its top, so the next push out leaves it.
// wideNow: it is as small as it gets, but one may have dragged down.
const wideNow = () => shelved.value && stands() && cam.value.s < whole.value.s * 1.03
const wide = () => wideNow() && Math.abs(cam.value.y - whole.value.y) * cam.value.s < free.value * 0.2
function outwards(): boolean {
  if (!wideNow()) return false
  if (wide()) emit('leave')
  else go(null)
  return true
}

// onward goes on to the card at a point, or first to its milestone, when that is as
// large as it gets already: there is nothing left to zoom.
function onward(x: number, y: number): boolean {
  const p = flying ? null : under(x, y, () => true)
  const id = p && !onShelf(p.card) && onwardTo({ id: p.card.id, inside: p.inside }, looking.value, cam.value.s, (id) => camTo(id).s)
  if (!id) return false
  fly(id)
  emit('look')
  return true
}

// bounded keeps the scale between the whole map and the card at the point, which
// grows until it is as large as one flies to it. A little smaller than the whole map is fine, as long as the tiles of the
// projects stay targets that do not overlap.
function bounded(s: number, x: number, y: number): number {
  const all = whole.value.s
  const p = under(x, y, (r) => r.w > 24)
  // All of a project's map is so close that a tile in a milestone may be as large as it
  // gets while the milestone is not.
  const around = shelved.value && p?.inside ? camTo(p.inside).s : 0
  const max = !p ? all * 12 : onShelf(p.card) ? all * 3 : Math.max(camTo(p.card.id).s, around)
  return clamp(s, shelved.value ? all : Math.min(all * 0.96, Math.max(all * 0.8, 0.26)), Math.max(max, cam.value.s))
}

function zoom(by: number, { x, y }: { x: number; y: number }) {
  flying = null
  strayed = false
  stir()
  goal = { s: bounded((goal?.s ?? cam.value.s) * Math.exp(by), x, y), x, y }
  run()
}
// inView is where the keys zoom: at the card one reads, else in the middle.
function inView() {
  const p = looking.value && !holds(looking.value) && props.layout.placed.get(looking.value)
  if (!p) return middle.value
  const r = onScreen(p.box, cam.value, view.value)
  return { x: r.x + r.w / 2, y: r.y + r.h / 2 }
}
function move(dx: number, dy: number, point?: { x: number; y: number }, out?: boolean) {
  flying = goal = null
  strayed = true
  cam.value = { ...cam.value, x: cam.value.x - dx / cam.value.s, y: cam.value.y - dy / cam.value.s }
  notice(point, out)
}
// The card's link does the navigation; a click on a card that needs the owner,
// or on a button in it that is no link, also opens the panel. Enter is a click
// without a pointer (detail 0), and then the panel gets the focus.
function onOpen(card: AnyCard, e: MouseEvent) {
  // A click on the card one is on already goes on into it, as one on a line of the past.
  if ((onShelf(card) || !strayed) && ended(card.id)) {
    // The second half of a double click is no click of its own.
    if (e.detail < 2) into(card.id)
    return
  }
  // The newest month has nothing to open.
  if (onShelf(card)) return stay(card.id)
  fly(card.id)
  if (card.needs?.length) emit('act', card.id, e.detail ? '' : 'panel')
}
function onPress(e: MouseEvent) {
  const [button, id] = [(e.target as Element).closest<HTMLElement>('[data-map-need-button],[data-map-card-talk]'), idAt(e)]
  if (!button || !id) return
  const need = button.dataset.mapNeedButton
  emit('act', id, need === undefined ? 'box' : e.detail ? '' : 'panel', need)
}
function go(id: string | null) {
  fly(id)
  emit('open', id)
}
// out goes one level up: from an issue to its milestone, from a past milestone to its
// month, which it then closes, else to the whole map, and from that of a project out of it.
function out() {
  const here = looking.value ? props.layout.placed.get(looking.value) : undefined
  const month = here && onShelf(here.card) ? props.layout.placed.get(here.card.kind === 'month' ? here.card.id : (here.card.parent ?? ''))?.card : undefined
  if (month?.monthInfo?.open && !month.monthInfo.newest) {
    if (month.id === looking.value) return into(month.id)
    looking.value = month.id
    emit('open', month.id)
    return focusOn(month.id)
  }
  // On the way to all of it counts too: one may press Escape twice in a row.
  if (shelved.value && !looking.value && (flying || wide())) return emit('leave')
  go(here?.inside ?? null)
}
// onGround: a click beside the cards goes out, but not out of the map of a project, and not
// away from a line of the past.
const onGround = () => void ((shelved.value && (!looking.value || onShelf(cardOf(looking.value)!))) || out())
// follow keeps a card where it is in the window while its place changes from
// was to now.
function follow(was: Box, now: Box) {
  strayed ||= !flying && was.h !== now.h
  if (was.x === now.x && was.y === now.y && was.w === now.w && (!flying || was.h === now.h)) return
  if (flying) return fly(looking.value)
  strayed = true
  const k = now.w / was.w
  const c = cam.value
  cam.value = { x: now.x + (c.x - was.x) * k, y: now.y + (c.y - was.y) * k, s: c.s / k }
  if (goal) goal.s /= k
}
// reveal moves the map so that a card the keyboard is on shows whole.
function reveal(id: string) {
  const v = view.value
  const p = props.layout.placed.get(id)
  if (!p) return
  const r = drawn(p, onScreen(p.box, cam.value, v))
  const by = (at: number, size: number, from: number, to: number) => (size > to - from ? (at > to - target || at + size < from + target ? from - at : 0) : clamp(at, from, to - size) - at)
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
  const push = pushed(e.timeStamp)
  if (push === 'spent') return
  const r = stage.value!.getBoundingClientRect()
  const [x, y] = [e.clientX - r.left, e.clientY - r.top]
  const at = under(x, y, () => true)?.card.id
  if (dy < 0 && push === 'new' && ended(at)) {
    spend()
    return into(at)
  }
  if (dy > 0 && push === 'new' && outwards()) return spend()
  if (dy < 0 && push === 'new' && onward(x, y)) return spend()
  zoom(-clamp(dy, -140, 140) * (e.ctrlKey ? 0.011 : 0.0021), { x, y })
}

// Fingers and the mouse. moved tells a drag from a click.
const pointers = new Map<number, { x: number; y: number }>()
let moved = 0
let spread = 0
// pinch is how far apart two fingers were when they came down on a card that is as
// large as it gets (pinched), else 0. closing is that where a pinch leads out of the map of
// a project.
let pinch = 0
let pinched = ''
let closing = 0
// pressed is where the last click was, and broke says that the pointer came down
// during a flight, which stops it.
let pressed: { x: number; y: number } | null = null
let broke = false
const dragging = ref(false)
function onDown(e: PointerEvent) {
  // Ctrl and a click open the menu on a Mac, and no pointerup comes.
  if (e.button || e.ctrlKey) return
  // The first finger down: one still noted went up where no event came, since
  // a zoom took away the button it was on.
  if (e.isPrimary) pointers.clear()
  if (!pointers.size) moved = 0
  pointers.set(e.pointerId, { x: e.clientX, y: e.clientY })
  spread = pinch = closing = 0
  if (pointers.size === 2) {
    const [a, b] = [...pointers.values()] as [{ x: number; y: number }, { x: number; y: number }]
    const r = stage.value!.getBoundingClientRect()
    // Over a card in the one in view the zoom goes on to that card.
    const at = under((a.x + b.x) / 2 - r.left, (a.y + b.y) / 2 - r.top, () => true)?.card.id
    const d = Math.hypot(a.x - b.x, a.y - b.y)
    if (ended(at)) [pinch, pinched] = [d, at]
    if (wideNow()) closing = d
  }
  broke = !!flying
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
  const [goes, leaves] = [pinch && d > pinch * 1.25, closing && d < closing * 0.75]
  if (goes || leaves) {
    pinch = closing = 0
    pointers.clear()
    dragging.value = false
    if (goes) into(pinched)
    else outwards()
    return
  }
  if (spread) stir()
  if (spread) cam.value = zoomAt(cam.value, view.value, x, y, bounded((cam.value.s * d) / spread, x, y))
  moved = 99
  // The first move of two fingers says nothing about in or out yet.
  move(dx / 2, dy / 2, { x, y }, !spread || d < spread)
  spread = d
}
function onUp(e: PointerEvent) {
  pointers.delete(e.pointerId)
  spread = 0
  if (!pointers.size) dragging.value = false
  if (!resting.value && !frame) rest()
}
// The end of a drag is no click on the card below it.
function onClickCapture(e: MouseEvent) {
  const drag = moved >= 6
  moved = 0
  // Enter on a card is a click without a pointer (detail 0).
  if (!e.detail) return
  // A second press on the same spot during the flight belongs to the first, whatever
  // lies there by now: the camera flies on.
  const again = !drag && broke && !!pressed && Math.hypot(e.clientX - pressed.x, e.clientY - pressed.y) < 6
  pressed = drag ? null : { x: e.clientX, y: e.clientY }
  if (!drag && !again) return
  e.preventDefault()
  e.stopPropagation()
  if (again) fly(looking.value)
}

// Keys: arrows go to the next card that way, + - 0 zoom, Escape goes out.
function onKey(e: KeyboardEvent) {
  if (props.off || e.metaKey || e.ctrlKey || e.altKey || e.defaultPrevented || textEntry(e.target)) return
  if ((e.target as Element | null)?.closest?.('[role=dialog],[role=menu],[role=listbox],[data-map-panel]')) return
  if (e.key === 'Escape') out()
  else if (e.key === '+' || e.key === '=') {
    const { x, y } = inView()
    // A line of the past that has the focus is no larger than any other.
    const on = focused.value && onShelf(cardOf(focused.value) ?? { kind: 'project' }) ? focused.value : looking.value
    const end = ended(on)
    // A key held down stops at the card. Else it leads one level in, as a push of the
    // wheel: to the card in the middle first, then to a page.
    if (e.repeat ? !end : on !== looking.value || !onward(x, y)) end ? into(on) : zoom(0.5, { x, y })
  }
  else if (e.key === '-') e.repeat || !outwards() ? zoom(-0.5, inView()) : undefined
  else if (e.key === '0') go(null)
  else if (e.key.startsWith('Arrow')) {
    const from = focused.value ?? looking.value
    const next = neighbour(from, e.key)
    if (!next) return
    stage.value?.querySelector<HTMLElement>(`[data-map-card="${CSS.escape(next)}"] [data-map-link]`)?.focus({ preventScroll: true })
  } else return
  e.preventDefault()
}
// neighbour is the closest card in a key's direction, those straight ahead
// first. The issues of a milestone count only once the window is on it, and
// from one of them the milestone around it does not.
function neighbour(from: string | null, key: string): string | null {
  const room = looking.value && (props.layout.placed.get(looking.value)?.inside ?? looking.value)
  const here = from ? onScreen(boxOf(from), cam.value, view.value) : { x: 0, y: 0, w: 0, h: 0 }
  const [hx, hy] = [here.x + here.w / 2, here.y + here.h / 2]
  const around = from && props.layout.placed.get(from)?.inside
  let best: string | null = null
  let least = Infinity
  for (const s of shown.value) {
    if (s.id === from || s.id === around || s.small || (!s.step && !s.placed.inside) || (s.placed.inside && s.placed.inside !== room)) continue
    const { x, y, w, h } = s.r
    const [dx, dy] = [x + w / 2 - hx, y + h / 2 - hy]
    const along = key === 'ArrowRight' ? dx : key === 'ArrowLeft' ? -dx : key === 'ArrowDown' ? dy : -dy
    const off = key === 'ArrowRight' || key === 'ArrowLeft' ? Math.max(0, y - hy, hy - y - h) : Math.max(0, x - hx, hx - x - w)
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
// handed got it from a card in it, see focusOn().
let handed: string | null = null
function onFocus(e: FocusEvent) {
  const id = idAt(e)
  const back = id === left || id === handed
  focused.value = id
  left = handed = null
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

// order is the reading order of the cards: row by row, each with what is in it,
// which places.ts gives in the order one reads it.
const order = computed(() => {
  const all = [...props.layout.placed.values()]
  const byRow = (a: Placed, b: Placed) => Math.round((a.box.y - b.box.y) / 90) || a.box.x - b.box.x
  // The past comes last, in its own order.
  return [...all.filter((p) => !p.inside && !onShelf(p.card)).sort(byRow).flatMap((p) => [p, ...(inner.value.get(p.card.id) ?? [])]), ...all.filter((p) => onShelf(p.card))]
})
const inner = computed(() => {
  const out = new Map<string, Placed[]>()
  for (const p of props.layout.placed.values()) if (p.inside) out.set(p.inside, [...(out.get(p.inside) ?? []), p])
  return out
})
// marked are the cards around one that needs an owner.
const marked = computed(() => {
  const out = new Set<string>()
  for (const p of props.layout.placed.values()) {
    if (p.card.needs?.length) for (let up = p.card.parent; up; up = props.layout.placed.get(up)?.card.parent) out.add(up)
  }
  return out
})
// What a card says of others: a milestone's bar, the agent on an issue.
// They change with the map, not with the camera, so
// that a card is drawn again only then.
const bars = computed(() => new Map<string, Segment[]>([...props.layout.issues].map(([id, issues]) => [id, barOf(issues, props.now)])))
const owners = computed(() => ownersOf(props.links, live.value))
const ownerOf = (id: string) => {
  const issue = cardOf(owners.value.get(id) ?? '')
  return issue && `#${issue.iid}`
}
const arrowless = computed(() => new Map([...lostOf(props.links, live.value)].map(([id, from]) => [id, from.flatMap((f) => cardOf(f) ?? [])])))
const agents = computed(() => {
  const out = new Map<string, AnyCard>()
  for (const l of props.links) {
    const c = l.kind === 'on' ? props.layout.placed.get(l.from)?.card : undefined
    if (c?.kind === 'agent') out.set(l.to, c)
  }
  return out
})
const linked = computed(() => {
  void [props.links, props.layout]
  return new Map<string, ReturnType<typeof connections>>()
})
const none: never[] = []
function connectedOf(id: string) {
  const known = linked.value
  if (!known.has(id)) known.set(id, connections(id, props.links, cardOf))
  return known.get(id)!
}

// rooms are what the faces are laid out for: anew at another step, and when the
// zoom rests, not while it changes.
const rooms = new Map<string, Room & { form: Placed['form']; step: Step; for: { w: number; h: number } }>()
const line = ref(16)
let phone = false
function roomOf(p: Placed, step: Step, r: Box): Room {
  const id = p.card.id
  const had = rooms.get(id)
  // On a flight at once for its end, if it is the same step there.
  // Rows that are gone at the end are not laid out for it.
  const k = flying && !resting.value && !unread(p, flying.to.s) && stepOf((r.w * flying.to.s) / cam.value.s) === step ? flying.to.s / cam.value.s : 1
  // What one reads may lie over its neighbours, so it has the window's height.
  const whole = (id === lifted.value || id === leaving.value) && step > 2
  const [w, h] = [Math.max(1, Math.round(r.w * k) - 2), Math.round(whole ? Math.max(1, clear.value) : Math.min(step > 2 ? Infinity : p.form === 'tile' || p.form === 'project' || p.form === 'tag' ? line.value * tileMost[p.form] : Infinity, Math.max(3, r.h * k))) - 2]
  // The card one reads is laid out at once for another free width too, so that the camera
  // centres it with the height it gets.
  const waits = !resting.value && !(flying && k !== 1 && id === lifted.value)
  if (had && had.form === p.form && had.step === step && had.line === line.value && had.whole === whole && (waits || (had.for.w === w && had.for.h === h))) return had
  const most = isRound(p.card) ? drawn(p, { x: 0, y: 0, w, h }).w : Infinity
  const room = { least: whole ? r.h * k : undefined, form: p.form, w: Math.min(w, most), h: Math.min(h, most), line: line.value, phone, whole, step, for: { w, h } }
  rooms.set(id, room)
  return room
}

const shown = computed(() => {
  const v = view.value
  if (!v.w) return []
  // The bar lies over the top, on a phone another one over the bottom, and the
  // panel's column over the right.
  const [from, to, side] = [v.top - 16, v.h - v.bottom + 16, v.w - v.right + 16]
  // The map of a project goes on below the window. The two cards before and after those
  // one sees are there too, out of sight, so that the keys lead on.
  const next = new Set<string>()
  if (shelved.value) {
    const tops = order.value.filter((p) => !p.inside)
    const seen = tops.map((p) => visible(onScreen(placeOf(p), cam.value, v), v))
    for (const [i, p] of tops.entries()) if ([1, 2].some((n) => seen[i - n] || seen[i + n])) next.add(p.card.id)
  }
  const all = order.value.flatMap((item) => {
    if (away(item)) return []
    const id = item.card.id
    const place = onScreen(placeOf(item), cam.value, v)
    let r = drawn(item, place)
    const p: Placed = asMark(item) ? { ...item, form: 'mark' } : item
    // Not by the paper alone: a card whose place is in the window and whose paper
    // is not would go, lose the paper's height and come back, again and again.
    // The issues of the milestone in view are all there, for the Tab key.
    if ((!visible({ ...place, h: Math.max(place.h, r.h) }, v) && !next.has(id) && (!p.inside || p.inside !== looking.value)) || place.w < 3) return []
    // A card that slides is laid out for where it ends, once.
    const end = slide.value ? onScreen(item.box, cam.value, v) : place
    const step = stepOf(end.w)
    const room = roomOf(p, step, end)
    // At rest the room may be new, and its paper as high as before: does it
    // still fill it?
    if (resting.value) r = drawn(p, place)
    // scant: a bar, the column or the edge of the window leaves less than a
    // target of it, or not all of a lower one, so it is none. In the milestone in
    // view the Tab key still gets to it, and moves the window there: its link is
    // out of the window.
    const scant = Math.min(r.y + r.h, to) - Math.max(r.y, from) < Math.min(target, r.h - 0.5) || Math.min(r.x + r.w, side) - Math.max(r.x, 0) < Math.min(target, r.w - 0.5)
    const inView = (shelved.value && !p.inside) || id === looking.value || (!!p.inside && p.inside === looking.value)
    return {
      id,
      placed: p,
      r,
      step,
      room,
      // What is too small to hit is no target: the card around it stands for
      // it. A card on its own keeps its link.
      small: ((p.inside || isRound(p.card) || p.card.kind === 'mergeRequest') && (r.w < target || r.h < target)) || (scant && !inView),
      // cut: a bar lies over its first row, or on a phone over its last one, or
      // the column over its right, so it shows its buttons once it is the one in
      // view. A milestone has none but in the first rows, and once those are out
      // of the window the Tab key gets to them.
      cut: (r.y < from && (id !== looking.value || (holds(id) && r.y > -100))) || (id !== looking.value && (r.x + r.w > side || (v.w < 760 && !holds(id) && r.y + r.h > to))),
      style: { transform: `translate(${r.x.toFixed(1)}px, ${r.y.toFixed(1)}px)`, width: `${r.w.toFixed(1)}px`, height: `${r.h.toFixed(1)}px`, '--off': scant && inView ? '-999vw' : undefined },
    }
  })
  // What the card one reads lies over is no target either.
  const up = all.find((s) => s.id === lifted.value)
  if (up?.placed.inside) {
    const a = up.r
    for (const s of all) {
      const b = s.r
      if (s !== up && s.placed.inside === up.placed.inside && a.x < b.x + b.w - 1 && b.x < a.x + a.w - 1 && a.y < b.y + b.h - 1 && b.y < a.y + a.h - 1) s.small = true
    }
  }
  return all
})
const noteStyle = (box: Box) => {
  const r = onScreen(box, cam.value, view.value)
  return { transform: `translate(${r.x.toFixed(1)}px, ${r.y.toFixed(1)}px)`, width: `${r.w.toFixed(1)}px`, height: `${r.h.toFixed(1)}px` }
}
// The focus of a card that gets too small for it, or is covered, goes to the
// card that stands for it.
const lost = computed(() => {
  const id = focused.value
  const p = id ? props.layout.placed.get(id) : undefined
  if (!id || !p) return null
  const s = shown.value.find((x) => x.id === id)
  if (s ? !s.small : !away(p)) return null
  return p.inside ?? p.card.parent ?? null
})
watch(lost, (id) => id && focusOn(id))
// focusOn gives a card the focus, without moving the map.
// On a map that has just opened it is not drawn yet, and gets it then.
function focusOn(id: string) {
  handed = id
  const el = stage.value?.querySelector<HTMLElement>(`[data-map-card="${CSS.escape(id)}"] [data-map-link]`)
  el?.focus({ preventScroll: true })
  coming.value = el || view.value.w ? null : id
}
const coming = ref<string | null>(null)
watch(shown, () => coming.value && focusOn(coming.value), { flush: 'post' })

const lines = computed(() => {
  const all = linesOf(props.links, live.value, cam.value, view.value, hovered.value ?? focused.value, (id, r) => drawn(props.layout.placed.get(id)!, r), away, looking.value)
  const up = shown.value.find((s) => s.id === lifted.value)
  return up ? clearOf(all, up.id, up.r) : all
})
const lineLook = { rest: 'text-(--map-rest)', done: 'text-(--map-done)', run: 'text-(--map-run)', needs: 'text-(--map-needs)' }
// The line of an agent and of a pipeline is dotted and stands still. One line moves, by
// CSS alone: the one into an issue that runs, dashed. Without motion the dashes stay.
const moving = 'animate-[map-dashes_0.7s_linear_infinite]'
const dotted = '[stroke-dasharray:0.1_6] [stroke-linecap:round]'
const thick = computed(() => clamp(6 * cam.value.s, 2, 5))
// dots is the grid behind the map, a point every so many units. It is one
// layer that is moved and scaled, never drawn again: between 20 and 40 pixels
// it takes the next finer or coarser grid.
const dots = computed(() => {
  const { w, h } = view.value
  const { x, y, s } = cam.value
  const every = 28 * s
  const k = every / 28 / 2 ** Math.round(Math.log2(every / 28))
  const unit = 28 * k
  const at = (v: number) => ((v % unit) + unit) % unit - unit
  return { width: `${w / 0.7 + 84}px`, height: `${h / 0.7 + 84}px`, transform: `translate3d(${at(w / 2 - x * s).toFixed(1)}px, ${at(h / 2 - y * s).toFixed(1)}px, 0) scale(${k.toFixed(4)})` }
})

const same = (a: Cam, b: Cam) => a.s === b.s && a.x === b.x && a.y === b.y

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
    if (props.at !== looking.value) land()
  },
)
// The first cards; a card that is gone or has another place while the window
// is on it; and the whole map grown while all of it shows. Else the camera
// stays where it is.
watch(
  () => props.layout,
  (l, old) => {
    if (!old.placed.size && l.placed.size) return land(true)
    // Another shape of the window: everything has another place.
    if (l.tall !== old.tall) return fly(looking.value && l.placed.has(looking.value) ? looking.value : props.at, true)
    startSlide(l, old)
    const [was, now] = looking.value ? [old.placed.get(looking.value), l.placed.get(looking.value)] : []
    if (looking.value && !now) {
      // With nothing else in the window, on to the card it belonged to. On the map of a
      // project that is the project for an issue whose milestone has ended with it.
      flying = goal = null
      const up = shelved.value ? nearest(looking.value, (id) => l.placed.has(id)) : (was?.card.parent ?? null)
      if (shown.value.length) notice()
      else if (props.still) {
        looking.value = up && l.placed.has(up) ? up : null
        settled = false
        emit('look')
      } else {
        fly(up && l.placed.has(up) ? up : null)
        emit('look')
      }
    } else if (was && now) follow(was.box, now.box)
    else if (settled && !props.still && !looking.value && (['x', 'y', 'w', 'h'] as const).some((k) => l.all[k] !== old.all[k]) && !same(whole.value, flying?.to ?? cam.value)) fly(null)
    if (focused.value && !l.placed.has(focused.value)) {
      const up = old.placed.get(focused.value)?.card.parent
      focused.value = null
      if (up && l.placed.has(up)) focusOn(up)
    }
    // An element that moves in the page loses the focus.
    const had = focused.value
    if (had && l.placed.has(had)) void nextTick(() => document.activeElement === document.body && focusOn(had))
    for (const id of rooms.keys()) if (!l.placed.has(id)) rooms.delete(id)
    if (hovered.value && !l.placed.has(hovered.value)) hovered.value = null
  },
)
// startSlide lets the cards go to their new places from where they are now: when an
// issue starts, ends or is merged, its milestone gets higher or lower, and what stands
// below it moves. The camera follows the card in view, which does not move in the
// window, so all is seen from that one.
function startSlide(l: Layout, old: Layout) {
  const from = new Map<string, Box>()
  const [a, b] = looking.value && !flying ? [old.placed.get(looking.value)?.box, l.placed.get(looking.value)?.box] : []
  const k = a && b ? b.w / a.w : 1
  const seen = (r: Box): Box => (a && b ? { x: b.x + (r.x - a.x) * k, y: b.y + (r.y - a.y) * k, w: r.w * k, h: r.h * k } : r)
  for (const [id, p] of l.placed) {
    const was = old.placed.get(id)
    if (!was || was.inside !== p.inside) continue
    const at = seen(placeOf(was))
    if (Math.abs(at.x - p.box.x) + Math.abs(at.y - p.box.y) + Math.abs(at.w - p.box.w) + Math.abs(at.h - p.box.h) > 0.5) from.set(id, at)
  }
  slide.value = from.size && !calm.matches ? { from, start: 0, k: 0 } : null
  if (slide.value) run()
}
watch(view, (v, old) => {
  if (!v.w || (['w', 'h', 'top', 'bottom', 'right'] as const).every((k) => v[k] === old[k])) return
  // The first size: the cards may be there before the canvas, after the list.
  if (!old.w) return land(true)
  if (settled) fly(looking.value, v.w !== old.w || v.h !== old.h)
  // The bars of a phone come and go: what one dragged to stays where it is.
  // So do the columns beside it: what was in the middle is in the middle of the
  // rest.
  else if (v.h !== old.h || v.right !== old.right) cam.value = { ...cam.value, x: cam.value.x + (v.right - old.right) / 2 / cam.value.s, y: cam.value.y + (v.h - old.h) / 2 / cam.value.s }
})
// The two moves of the map itself wait for as long as one writes: nothing is
// left in the window, or the whole map has another size.
watch(
  () => props.still,
  (v) => {
    if (v || !props.layout.placed.size) return
    if (!shown.value.length) fly(looking.value)
    else if (settled && !looking.value && !same(whole.value, flying?.to ?? cam.value)) fly(null)
  },
)

// The map of a project keeps the width of the window while one is on its past, also when
// that changes: what one sees stays where it is.
watch(
  whole,
  (to, from) => {
    const here = looking.value ? props.layout.placed.get(looking.value) : undefined
    if (!shelved.value || settled || flying || to.s === from.s || !(here ? onShelf(here.card) : cam.value.s < from.s * 1.03)) return
    const v = view.value
    const [y, at] = here ? [onScreen(here.box, cam.value, v).y, here.box.y] : [v.top, cam.value.y + (v.top - v.h / 2) / cam.value.s]
    goal = null
    cam.value = { s: to.s, x: to.x, y: at + (v.h / 2 - y) / to.s }
  },
  { flush: 'post' },
)

let watcher: ResizeObserver | undefined
onMounted(() => {
  const el = stage.value!
  watcher = new ResizeObserver(() => {
    size.value = { w: el.clientWidth, h: el.clientHeight }
    phone = matchMedia('(max-width: 759.98px)').matches
    line.value = parseFloat(getComputedStyle(el).lineHeight) || 16
  })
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
  measure.disconnect()
  window.clearTimeout(restSoon)
  cancelAnimationFrame(frame)
  window.removeEventListener('pointermove', onMove)
  window.removeEventListener('pointerup', onUp)
  window.removeEventListener('pointercancel', onUp)
  window.removeEventListener('keydown', onKey)
})
defineExpose({ go, focusOn, looking: () => looking.value })
// A folded issue has no place, but others still name it and lead to it.
const issues = computed(() => new Map([...props.layout.issues.values()].flat().map((c) => [c.id, c])))
const cardOf = (id: string) => props.layout.placed.get(id)?.card ?? issues.value.get(id)
</script>

<template>
  <div
    ref="stage"
    data-map-canvas
    class="relative isolate touch-none overflow-clip bg-(--map-ground) text-map tabular-nums [--text-meta:0.8125rem] select-none **:touch-none"
    :class="dragging ? 'cursor-grabbing' : 'cursor-grab'"
    @pointerdown="onDown"
    @pointerover="onHover"
    @pointerleave="hovered = null"
    @focusin="onFocus"
    @focusout="onBlur"
    @click.capture="onClickCapture"
    @click.self="onGround"
    @click="onPress"
    @dragstart.prevent
  >
    <div class="pointer-events-none absolute top-0 left-0 z-0 origin-top-left bg-[radial-gradient(circle_at_center,var(--map-dot)_1px,transparent_1.4px)] bg-size-[28px_28px] will-change-transform" :style="dots" aria-hidden="true" data-map-dots />
    <!-- A project's lines run below the cards, the others over a milestone and below its issues. -->
    <svg v-for="over in [false, true]" :key="String(over)" class="pointer-events-none absolute inset-0 size-full" :class="over ? 'z-3' : 'z-0'" aria-hidden="true">
      <g v-for="l in lines.filter((x) => (x.kind !== 'owns' && x.kind !== 'next') === over)" :key="l.key" :class="[lineLook[l.look], l.mine && 'text-(--text)!']" :data-map-line="l.kind" :data-look="l.look" :data-mine="l.mine || undefined">
        <path :d="l.path" fill="none" stroke="currentColor" :stroke-width="l.thick ? thick : l.dotted ? 2.6 : 1.8" :class="[l.dotted ? dotted : l.moves ? '[stroke-dasharray:6_5]' : l.plan && '[stroke-dasharray:5_4]', l.moves && moving]" :data-moves="l.moves || undefined" />
        <path v-if="l.tip" :d="l.tip" fill="currentColor" stroke="none" />
      </g>
    </svg>
    <template v-for="s in shown" :key="s.id">
    <div class="absolute top-0 left-0 [contain:layout_style] has-[>a:focus-visible]:outline-2 has-[>a:focus-visible]:outline-offset-2 has-[>a:focus-visible]:outline-(--focus)" :class="[s.id === lifted ? 'z-7' : s.id === leaving ? 'z-6' : s.placed.depth ? 'z-5' : 'z-1', s.placed.form === 'agent' || s.placed.form === 'pipeline' ? 'rounded-full' : 'rounded-lg', s.cut && '[&_a:not([data-map-link])]:invisible [&_button]:invisible']" :style="s.style" :aria-hidden="s.small || undefined" :inert="s.small" :data-map-card="s.id">
      <MapCardView
        :card="s.placed.card"
        :form="s.placed.form"
        :step="s.step"
        :room="s.room"
        :now="now"
        :current="at === s.id"
        :small="s.small"
        :connected="onShelf(s.placed.card) ? none : s.step === 4 || (s.step === 3 && (at === s.id || s.room.whole)) ? connectedOf(s.id) : none"
        :marked="marked.has(s.id)"
        :hot="hovered === s.id"
        :agent="agents.get(s.id)"
        :of="ownerOf(s.id)"
        :lost="arrowless.get(s.id) ?? none"
        :bar="bars.get(s.id)"
        :head="holds(s.id) ? headOf(s.id) : undefined"
        :requirements="layout.requirements.get(s.id)"
        :merged="mergedIn(s.id)"
        :alone="holds(s.id) && !opened(s.id)"
        :parts="parts?.get(s.id)"
        :busy="layout.stands.get(s.id)?.large"
        @open="onOpen"
      />
    </div>
    <UButton v-for="f in [foldOf(s.id)].filter((x) => !!x)" :key="`${s.id} fold`" class="absolute top-0 left-0 z-5 justify-start rounded-sm bg-(--tone-success-bg) px-2 py-0 text-map text-(--tone-success-fg) hover:underline" :style="f.style" color="success" variant="soft" icon="i-lucide-check" :trailing-icon="f.open ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'" :label="f.says" :aria-expanded="f.open" :inert="f.covered" :ui="{ leadingIcon: 'size-4', trailingIcon: 'size-4' }" :data-map-fold="s.id" @click="emit('fold', s.id)" />
    </template>
    <MapNote v-for="n in layout.notes" :key="n.says" :says="n.says" :project="inside!" class="absolute top-0 left-0 z-1" :style="noteStyle(n.box)" @again="emit('again')" />
  </div>
</template>
