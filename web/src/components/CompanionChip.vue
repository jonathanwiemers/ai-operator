<script setup lang="ts">
import UTooltip from '@nuxt/ui/components/Tooltip.vue'
import { computed } from 'vue'
import { companionLabel, companionRef, companionTitle, companionTone } from '../companion'
import type { CompanionView } from '../types'
import Badge from './Badge.vue'
import ExtLink from './ExtLink.vue'

// CompanionChip is an issue's companion merge request: its landing chip,
// with the reason as tooltip, linking to the merge request. plain renders
// it without the link, for a card that is a link itself. named puts the
// merge request (project!iid, the project before it has one) into the chip,
// for an issue with several or a companion not pushed yet.
const props = defineProps<{ companion: CompanionView; plain?: boolean; named?: boolean }>()

const tone = computed(() => companionTone(props.companion))
const label = computed(() => (props.named ? `${companionRef(props.companion)} · ` : '') + companionLabel(props.companion))
const title = computed(() => companionTitle(props.companion))
</script>

<template>
  <UTooltip v-if="!plain && companion.mrURL" :text="title">
    <ExtLink :href="companion.mrURL" class="max-w-full hover:no-underline" data-companion-chip>
      <Badge :tone="tone" class="max-w-full"><span class="min-w-0 truncate">companion: {{ label }}</span></Badge>
    </ExtLink>
  </UTooltip>
  <Badge v-else :tone="tone" :title="title" class="max-w-full" data-companion-chip><span class="min-w-0 truncate">companion: {{ label }}</span></Badge>
</template>
