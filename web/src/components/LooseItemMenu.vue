<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UDropdownMenu, { type DropdownMenuItem } from '@nuxt/ui/components/DropdownMenu.vue'
import { computed } from 'vue'
import type { ChatCommand } from '../chatState'
import type { LooseItem } from '../generated/views'
import { itemActions } from '../looseIssues'

// LooseItemMenu is the ⋯ menu of an unfinished issue of the loose issues queue:
// Resume, Drop and Merge head where they apply (itemActions). Only for a user
// who may act on the queue. sending is the key of the command on its way.
const props = defineProps<{ item: LooseItem; sending: string }>()
const emit = defineEmits<{ command: [cmd: ChatCommand, key: string] }>()

const items = computed((): DropdownMenuItem[] =>
  itemActions(props.item).map((a) => ({ label: a.label, disabled: !!props.sending, onSelect: () => emit('command', a.cmd, `${a.id}:${props.item.iid}`) })),
)
</script>

<template>
  <UDropdownMenu v-if="items.length" :items="items" :content="{ align: 'end' }" :ui="{ content: 'z-40', item: 'min-h-11 tablet:min-h-0' }">
    <UButton
      color="neutral"
      variant="outline"
      size="xs"
      icon="i-lucide-ellipsis"
      class="justify-center max-tablet:min-h-11 max-tablet:min-w-11"
      :loading="sending.endsWith(`:${item.iid}`)"
      :aria-label="`Actions for #${item.iid}`"
      :data-loose-menu="item.iid"
    />
  </UDropdownMenu>
</template>
