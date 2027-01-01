import { computed, onScopeDispose, shallowRef, watch } from 'vue'
import { transcriptURL } from './client'
import { transcriptKey, transcriptStreams, type TranscriptOf, type TranscriptReader } from './transcriptStreams'

const read = transcriptStreams((of) => new EventSource(transcriptURL(of.namespace, of.name, of.task)))

// useTranscript reads the live transcript of a run while the component is there, and
// shares its stream with all who read the same run. null reads none; another run is
// another stream. delay is how many milliseconds one stays before it opens, and retry
// says whether to try again while its pod is not available.
export function useTranscript(of: () => TranscriptOf | null, delay = 0, retry?: () => boolean) {
  const reader = shallowRef<TranscriptReader | null>(null)
  watch(
    () => (of() ? transcriptKey(of()!) : ''),
    () => {
      const last = reader.value
      const to = of()
      reader.value = to && read(to, delay, retry)
      last?.leave()
    },
    { immediate: true },
  )
  onScopeDispose(() => reader.value?.leave())
  return { stream: computed(() => reader.value?.stream ?? null), reconnect: () => reader.value?.reconnect() }
}
