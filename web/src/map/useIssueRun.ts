// The run of an issue at work whose live transcript its page, its large card and the
// panel show (docs/specs/desk-live-map.spec.md, "B. Plan on the map"). Each reads it
// with useTranscript, and they share one stream.
import { computed, shallowRef, watch } from 'vue'
import type { MapCard } from '../generated/views'
import type { TranscriptOf } from '../transcriptStreams'

// opensAfter: who only zooms past an issue opens nothing.
export const opensAfter = 500

// useIssueRun: of is the run one reads while reads is true, null without one. The map
// names a run only while it is in progress; one that ends stays, and over says that it
// has ended.
export function useIssueRun(card: () => MapCard | undefined, reads: () => boolean = () => true) {
  const of = shallowRef<TranscriptOf | null>(null)
  let read: string | undefined
  watch(
    () => [reads(), card()?.id, card()?.issueInfo?.transcript] as const,
    ([on, id, run]) => {
      const c = card()
      if (on && c && run) of.value = { namespace: c.namespace, name: c.project, ...run }
      else if (!on || (id && id !== read)) of.value = null
      if (id) read = id
    },
    { immediate: true, flush: 'sync' },
  )
  return { of, over: computed(() => !!of.value && !card()?.issueInfo?.transcript) }
}
