<script setup lang="ts">
// The offer to reload when the server runs another version than this page
// (deskVersion.ts). A lazy component holding the whole offer, so the first
// load stays small (docs/contributing/web-ui.md, "Bundle budget").
import { computed, onBeforeUnmount, onMounted, provide, ref, watch } from 'vue'
import UBanner from '@nuxt/ui/components/Banner.vue'
import { session } from '../api'
import { getAbout } from '../client'
import { dismissedVersion, dismissVersion, loadedVersion, versionOffer } from '../deskVersion'
import { reloadDesk } from '../signInAgain'
import { announce } from '../ui/useAnnounce'

// UBanner calls useHead(), which throws without an unhead instance, and main.ts
// installs none on purpose (it would add a <style> the CSP refuses). A banner
// without an id pushes no tags, so a head that takes and drops input is enough.
provide('usehead', { ssr: true, push: () => ({ patch: () => undefined, dispose: () => undefined }) })

const pageVersion = loadedVersion()
const dismissed = ref(dismissedVersion())
const offer = computed(() => versionOffer(pageVersion, session.about?.version, dismissed.value))
watch(offer, (v) => v && announce(`Desk ${v} is running. Reload to use it.`), { immediate: true })
// Back in the foreground: look again, at most once per 30 s.
let last = Date.now()
function onVisible() {
  if (document.visibilityState !== 'visible' || Date.now() - last < 30_000) return
  last = Date.now()
  getAbout().then((a) => (session.about = a), () => undefined)
}
onMounted(() => document.addEventListener('visibilitychange', onVisible))
onBeforeUnmount(() => document.removeEventListener('visibilitychange', onVisible))
function close() {
  if (!offer.value) return
  dismissed.value = offer.value
  dismissVersion(offer.value)
}
</script>

<template>
  <UBanner
    v-if="offer"
    color="neutral"
    :title="`Desk ${offer} is running`"
    :actions="[{ label: 'Reload', onClick: reloadDesk }]"
    close
    :ui="{ title: 'text-(--tone-info-fg)', close: 'text-(--tone-info-fg)' }"
    class="flex-none! bg-(--tone-info-bg) text-(--tone-info-fg)"
    @close="close"
  />
</template>
