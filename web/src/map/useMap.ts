import { onBeforeUnmount, onMounted, ref, shallowRef, type Ref, type ShallowRef } from 'vue'
import { mapEventsURL } from '../client'
import { eventStream } from '../eventStream'
import type { MapChange, MapSnapshot } from '../generated/views'
import { applyChange, renew } from './mapStore'

// useMap is the live map while the page is open: null until it has come.
// connected is false once the stream has been lost for some seconds; what was
// there stays.
export function useMap(): { map: ShallowRef<MapSnapshot | null>; connected: Ref<boolean> } {
  const map = shallowRef<MapSnapshot | null>(null)
  const connected = ref(true)
  let end: (() => void) | undefined
  onMounted(() => {
    end = eventStream(mapEventsURL(), {
      on: {
        map: (e) => (map.value = renew(map.value, JSON.parse(e.data) as MapSnapshot)),
        change: (e) => map.value && (map.value = applyChange(map.value, JSON.parse(e.data) as MapChange)),
      },
      opened: () => (connected.value = true),
      down: () => (connected.value = false),
    })
  })
  onBeforeUnmount(() => end?.())
  return { map, connected }
}
