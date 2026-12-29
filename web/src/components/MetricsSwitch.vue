<script setup lang="ts" generic="T extends string">
// The toolbar of a Metrics section (docs/contributing/web-ui.md, "Metrics
// page"): UTabs pills that pick what the section shows. A local switch, not
// in the URL. Attributes go to the pills.
import UDashboardToolbar from '@nuxt/ui/components/DashboardToolbar.vue'
import UTabs from '@nuxt/ui/components/Tabs.vue'
import { pillTabsUi, toolbarUi } from '../pageHeader'

defineOptions({ inheritAttrs: false })
const props = defineProps<{ items: { value: T; label: string }[]; label: string }>()
const picked = defineModel<T>({ required: true })

function pick(v: string | number) {
  const item = props.items.find((i) => i.value === v)
  if (item) picked.value = item.value
}
</script>

<template>
  <UDashboardToolbar class="mb-0" :ui="toolbarUi" data-tab-toolbar>
    <template #left>
      <UTabs
        :model-value="picked"
        :items="items"
        variant="pill"
        size="sm"
        :content="false"
        :ui="pillTabsUi"
        :aria-label="label"
        v-bind="$attrs"
        @update:model-value="pick"
      />
    </template>
  </UDashboardToolbar>
</template>
