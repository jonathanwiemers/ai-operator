import type { Tone } from './format.ts'
import type { StreamEvent } from './types'

// The lesson events of a project's stream (internal/research/store/lessons.go).
// Their summary is the proposal's title, so the badge says what it is and
// what became of it. Title and reason are untrusted text.

const badges: Partial<Record<StreamEvent['kind'], { label: string; tone: Tone }>> = {
  'lesson.proposed': { label: 'lesson proposed', tone: 'info' },
  'lesson.accepted': { label: 'lesson accepted', tone: 'success' },
  'lesson.dismissed': { label: 'lesson dismissed', tone: 'muted' },
  'lesson.expired': { label: 'lesson expired', tone: 'muted' },
}

// lessonEventBadge is the badge of a lesson event, undefined for the other
// kinds.
export function lessonEventBadge(e: Pick<StreamEvent, 'kind'>): { label: string; tone: Tone } | undefined {
  return badges[e.kind]
}
