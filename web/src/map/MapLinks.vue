<script setup lang="ts">
// The links of a card close up on the live map: to its page and to GitLab.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed } from 'vue'
import { safeURL } from '../format'
import type { MapCard } from '../generated/views'
import type { Step } from './camera'
import { pageOf } from './describe'

const props = defineProps<{ card: MapCard; step: Step }>()
const page = computed(() => pageOf(props.card))
const gitlab = computed(() => safeURL(props.card.url))
</script>

<template>
  <UButton v-if="page" class="pointer-events-auto min-h-6" size="xs" color="neutral" variant="outline" :to="page" label="Open page" />
  <UButton v-if="gitlab && (step > 3 || !page)" class="pointer-events-auto min-h-6" size="xs" color="neutral" variant="outline" :to="gitlab" target="_blank" label="GitLab" trailing-icon="i-lucide-external-link" />
</template>
