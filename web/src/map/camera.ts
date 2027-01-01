// The camera of the live map (docs/specs/desk-live-map.spec.md): where on the
// map the window looks and how close, and what a card shows at a width. No
// DOM here: node tests it.

// Box is a card's place, in the map's own units.
export interface Box {
  x: number
  y: number
  w: number
  h: number
}

// Cam is the point of the map in the middle of the window, and pixels per
// unit.
export interface Cam {
  x: number
  y: number
  s: number
}

// View is the window: its size, and the part of it that nothing covers.
export interface View {
  w: number
  h: number
  left: number
  right: number
  top: number
  bottom: number
}

export const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v))

// onScreen is b in pixels of the window.
export function onScreen(b: Box, cam: Cam, v: View): Box {
  return { x: (b.x - cam.x) * cam.s + v.w / 2, y: (b.y - cam.y) * cam.s + v.h / 2, w: b.w * cam.s, h: b.h * cam.s }
}

// visible: any part of r, a box on the screen, is in the window.
export function visible(r: Box, v: View): boolean {
  return r.x < v.w && r.y < v.h && r.x + r.w > 0 && r.y + r.h > 0
}

// fit is the camera that shows b as large as the free part of the window
// allows, in its middle, but no wider than most pixels.
export function fit(b: Box, v: View, most = Infinity): Cam {
  const w = Math.max(1, v.w - v.left - v.right)
  const h = Math.max(1, v.h - v.top - v.bottom)
  const s = Math.min(w / b.w, h / b.h, most / b.w)
  return { s, x: b.x + b.w / 2 - (v.left - v.right) / 2 / s, y: b.y + b.h / 2 - (v.top - v.bottom) / 2 / s }
}

// fitSheet is the camera that shows the milestone b. In a window that is higher
// than wide it takes the width, from the top of the free part: what is below
// one drags there. In others it fits whole, unless its lowest card, least units
// high, would then be no target.
export function fitSheet(b: Box, v: View, least: number, tall: boolean): Cam {
  const c = fit(b, v)
  const widest = Math.max(1, v.w - v.left - v.right) / b.w
  const s = tall ? widest : Math.min(widest, Math.max(c.s, (target + 0.5) / least))
  return s === c.s && !tall ? c : { s, x: b.x + b.w / 2 - (v.left - v.right) / 2 / s, y: b.y + (v.h / 2 - v.top) / s }
}

// zoomAt is cam at scale s with the point under (px, py) staying there.
export function zoomAt(cam: Cam, v: View, px: number, py: number, s: number): Cam {
  const dx = px - v.w / 2
  const dy = py - v.h / 2
  return { s, x: cam.x + dx / cam.s - dx / s, y: cam.y + dy / cam.s - dy / s }
}

// Step is how much a card shows: a block, its title, its state too, its
// facts, everything. It follows from the card's width on the screen alone, so
// a phone and a wide screen agree.
export type Step = 0 | 1 | 2 | 3 | 4
const steps = [72, 150, 320, 620]

export function stepOf(width: number): Step {
  const i = steps.findIndex((w) => width < w)
  return (i < 0 ? 4 : i) as Step
}

// openFrom is the width from which a card shows the cards inside it.
export const openFrom = 150

// opens: a milestone of this width shows the cards inside it. The band above
// them, head being its height as a part of the width, has room for its name.
export const opens = (width: number, head: number, line: number) => width >= openFrom && width * head >= line

// rowReads: the tile or line b of an issue shows at s pixels per unit. It is high
// enough for its text, at line pixels a line, or a target, and wide enough for
// its sign and its number: a colour alone says nothing.
export const rowReads = (b: Pick<Box, 'w' | 'h'>, s: number, line: number) => b.h * s >= Math.min(target, line * 0.89) && b.w * s >= line * 2.85 + 6

// readingWidth is how wide a card gets when one flies to it, in pixels: its
// type does not grow, so in a wide window more would be an empty sheet. It is
// just enough for the closest step. A milestone, which holds other cards,
// takes the whole window.
export const readingWidth = 640

// workWidth is that of a large card, which has a second column then. One that is wider
// in its milestone stays so: one goes on to it and never back out.
export const workWidth = 860

// onwardTo is where a new push of the wheel leads when what it is on gets no larger:
// from the whole map or another card to the milestone around a card, from there to the
// card itself. s is the scale now, at the one of the card, or of its milestone. null: the
// push zooms as always.
export function onwardTo(card: { id: string; inside: string | null }, looking: string | null, s: number, at: (id: string) => number): string | null {
  const id = card.inside && looking !== card.inside && looking !== card.id ? card.inside : card.id
  return id !== looking && s > at(id) * 0.97 && s < at(id) * 1.1 ? id : null
}

// counts: the window is on a card in a milestone at this scale. zoomed: one zoomed in
// at it, and it is as large as it gets, also when its milestone is no smaller. on: the
// window was on it, which lasts while it gets smaller, but not where its milestone is
// about as large.
export function counts(s: number, card: number, around: number, { zoomed, on }: { zoomed: boolean; on: boolean }): boolean {
  if (on) return s > card * (card < around * 1.1 ? 0.93 : 0.6)
  return s > card * 0.6 && (s > around * 1.1 || (zoomed && s > card * 0.97))
}

// A large card has to be this wide and high to say what it is (workShows): in lines of
// the map's text, with large text no more than these pixels.
const large = { w: 12.5, h: 4.7, most: { w: 205, h: 80 } }
const largeAt = (line: number) => ({ w: Math.min(large.most.w, line * large.w), h: Math.min(large.most.h, line * large.h) })
export const largeReads = (b: Pick<Box, 'w' | 'h'>, s: number, line: number) => b.w * s >= largeAt(line).w && b.h * s >= largeAt(line).h
// leastOf is how high a card may be taken for in fitSheet, which makes that a target:
// a large one has to be readable then.
export const leastOf = (b: Pick<Box, 'w' | 'h'>, isLarge: boolean, line: number) =>
  isLarge ? Math.min((b.w * target) / largeAt(line).w, (b.h * target) / largeAt(line).h) : Math.min(b.w, b.h)

// circleSize is how large a circle is drawn at most: its text does not grow.
export const circleSize = { agent: 400, pipeline: 240 }

// target is the least width and height of what takes a click or the focus, in
// pixels (WCAG 2.2, 2.5.8).
export const target = 24

// Flight is the way from one camera to another in ms milliseconds; at gives
// the camera at a share k of it.
export interface Flight {
  ms: number
  at: (k: number) => Cam
}

// flight pulls back, travels and goes in, as Van Wijk and Nuij describe it
// ("Smooth and efficient zooming and panning", 2003): the way shows how the
// two places lie to each other.
export function flight(from: Cam, to: Cam, width: number): Flight {
  const rho = 1.25
  const w0 = width / from.s
  const w1 = width / to.s
  const dx = to.x - from.x
  const dy = to.y - from.y
  const d = Math.hypot(dx, dy)
  let length: number
  let on: (t: number) => { u: number; w: number }
  if (d < 1e-6 * w0) {
    length = Math.log(w1 / w0) / rho
    on = (t) => ({ u: 0, w: w0 * Math.exp(rho * t * length) })
  } else {
    const r2 = rho * rho
    const b = (w: number, sign: number) => (w1 * w1 - w0 * w0 + sign * r2 * r2 * d * d) / (2 * w * r2 * d)
    const r = (x: number) => Math.log(Math.sqrt(x * x + 1) - x)
    const r0 = r(b(w0, 1))
    length = (r(b(w1, -1)) - r0) / rho
    on = (t) => {
      const s = rho * t * length + r0
      return { u: (w0 / (r2 * d)) * (Math.cosh(r0) * Math.tanh(s) - Math.sinh(r0)), w: (w0 * Math.cosh(r0)) / Math.cosh(s) }
    }
  }
  return {
    ms: clamp(Math.abs(length) * 420, 280, 1500),
    at(k) {
      if (k >= 1) return to
      const p = on(k < 0.5 ? 2 * k * k : 1 - 2 * (1 - k) * (1 - k))
      return { x: from.x + p.u * dx, y: from.y + p.u * dy, s: width / p.w }
    },
  }
}

// slid is the box on the way from a to b, at a share k of it.
export function slid(a: Box, b: Box, k: number): Box {
  const e = 1 - (1 - k) ** 3
  const at = (x: number, y: number) => x + (y - x) * e
  return { x: at(a.x, b.x), y: at(a.y, b.y), w: at(a.w, b.w), h: at(a.h, b.h) }
}
