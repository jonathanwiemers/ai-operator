// How a Desk tone looks on Nuxt UI's UBadge (docs/contributing/design.md, "Badge tones").
// The class strings are literal so Tailwind finds them.
import type { Tone } from './format'

export interface BadgeLook {
  color: 'neutral' | 'info' | 'secondary' | 'success' | 'warning' | 'error'
  variant: 'soft'
  // Where the kit's soft variant would differ from the Desk's tone tokens.
  class: string
}

export const badgeLook: Record<Tone, BadgeLook> = {
  neutral: { color: 'neutral', variant: 'soft', class: 'bg-(--tone-neutral-bg) text-(--tone-neutral-fg)' },
  muted: { color: 'neutral', variant: 'soft', class: 'bg-(--tone-muted-bg) text-(--tone-muted-fg)' },
  info: { color: 'info', variant: 'soft', class: 'bg-(--tone-info-bg) text-(--tone-info-fg)' },
  progress: { color: 'secondary', variant: 'soft', class: 'bg-(--tone-progress-bg) text-(--tone-progress-fg)' },
  success: { color: 'success', variant: 'soft', class: 'bg-(--tone-success-bg) text-(--tone-success-fg)' },
  warning: { color: 'warning', variant: 'soft', class: 'bg-(--tone-warning-bg) text-(--tone-warning-fg)' },
  danger: { color: 'error', variant: 'soft', class: 'bg-(--tone-danger-bg) text-(--tone-danger-fg)' },
}

// primaryButton is the :class of a solid primary UButton whose label must
// reach 4.5:1: Nuxt UI's own label is 3.2:1 on the red in dark, and its
// lighter hover is 3.6:1 in light.
export const primaryButton = 'text-white hover:bg-(--ui-color-primary-600) active:bg-(--ui-color-primary-600)'

// toneText is the text colour of a tone, as a Badge of that tone has it:
// a page's status in the headline (decision 4: the status is stated once,
// there) and a result in a meta line.
export const toneText: Record<Tone, string> = {
  neutral: 'text-(--tone-neutral-fg)',
  info: 'text-(--tone-info-fg)',
  progress: 'text-(--tone-progress-fg)',
  success: 'text-(--tone-success-fg)',
  warning: 'text-(--tone-warning-fg)',
  danger: 'text-(--tone-danger-fg)',
  muted: 'text-(--text-3)',
}

// alertColor is the colour of a UAlert banner of a tone (decision 7: one
// colour per tone): the colour a Badge of that tone has, so a paused banner
// and a paused badge agree. Banners are variant="subtle" everywhere.
export type AlertColor = BadgeLook['color']
export function alertColor(tone: Tone): AlertColor {
  return badgeLook[tone].color
}
