<script setup lang="ts">
// Picks the one project a section shows (docs/contributing/web-ui.md,
// "Metrics page"): Prompt versions and Context list one project at a time
// while the page shows all. A local choice, not in the URL.
import USelectMenu from '@nuxt/ui/components/SelectMenu.vue'
import { computed } from 'vue'
import { menuProps } from '../metricsSelect'

const props = defineProps<{ projects: string[] }>()
const picked = defineModel<string>({ required: true })
const items = computed(() => props.projects.map((p) => ({ value: p, label: p })))
</script>

<template>
  <USelectMenu v-model="picked" :items="items" v-bind="menuProps" class="justify-self-start" aria-label="Project of this section" data-section-project />
</template>
