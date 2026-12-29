<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import type { Fix } from '../problemSummary'
import Markdown from './Markdown.vue'

// ProblemFixes lists the ways to fix a problem that the page has nowhere else
// (summaryFixes). canSend: the viewer may send commands, so a fix with one is a
// button (fix is emitted); else its command shows as text. sending: the key of
// the fix on its way. Every text is untrusted: markdown without HTML.
defineProps<{ fixes: Fix[]; canSend?: boolean; sending?: string | null }>()
const emit = defineEmits<{ fix: [f: Fix] }>()
</script>

<template>
  <ul class="m-0 grid list-none gap-1.5 p-0" data-fixes>
    <li v-for="f in fixes" :key="f.key" class="min-w-0">
      <UButton
        v-if="f.cmd && canSend"
        color="neutral"
        variant="outline"
        size="sm"
        class="min-h-11 max-w-full text-left wrap-anywhere tablet:min-h-0"
        :disabled="!!sending"
        @click="emit('fix', f)"
      >
        {{ sending === f.key ? '…' : f.text }}
      </UButton>
      <template v-else>
        <Markdown :text="f.text" />
        <code v-if="f.command" class="text-meta">{{ f.command }}</code>
      </template>
    </li>
  </ul>
</template>
