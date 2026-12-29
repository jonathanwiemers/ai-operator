<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { useToast } from '@nuxt/ui/composables/useToast'
import { computed, defineAsyncComponent, ref, watch } from 'vue'
import { session } from '../api'
import { primaryButton } from '../badgeTone'
import { getLooseIssues, undoLesson } from '../client'
import { connectGitLab } from '../connectGitLab'
import { errorMessage } from '../format'
import type { LessonRow } from '../generated/views'
import { issueToast, lessonAnchor, undoEffect, visible, whoMayAct } from '../lessons'
import { useBackClose } from '../ui/useBackClose'
import ExtLink from './ExtLink.vue'

// LessonUndo is the undo of a lesson that got worse: a button that asks first,
// for those who may act (canAct), who may for the others, or the issue once it
// is open. It stays mounted for every accepted lesson: a live reload may show
// the issue or another verdict while the dialog is open.
const UModal = defineAsyncComponent(() => import('@nuxt/ui/components/Modal.vue'))
const props = defineProps<{ row: LessonRow; canAct: boolean }>()
const emit = defineEmits<{ undone: [] }>()
// opened: the issue exists, though the row may not show it yet.
const [asking, sending, checking, opened] = [ref(false), ref(false), ref(false), ref(false)]
useBackClose(asking)
const toast = useToast()
const offered = computed(() => props.row.verdict === 'gotWorse' && !props.row.undo && !opened.value)

// takes: whether the project's queue takes the issue; null when it cannot be
// told, as for the operator's own project.
const takes = ref<boolean | null>(null)
const effect = computed(() => undoEffect(props.row, takes.value))
const loose = () => getLooseIssues(props.row.namespace, props.row.project)
async function ask() {
  asking.value = true
  takes.value = null
  if (props.row.target === 'operator') return
  checking.value = true
  takes.value = await loose().then((l) => l.take, () => null)
  checking.value = false
}

const owners = ref<string[]>([])
watch(
  () => offered.value && !props.canAct,
  async (others) => void (others && (owners.value = await loose().then((l) => l.ownerSubjects, () => []))),
  { immediate: true },
)
const who = computed(() => whoMayAct('undo a lesson', owners.value, session.me?.username ?? ''))

// left: the dialog is gone, and its button may be too, so the focus moves to
// the row. The timeout lets the dialog leave the page first.
const left = () =>
  setTimeout(() => {
    if (document.activeElement === document.body) document.getElementById(lessonAnchor(props.row.id))?.focus({ preventScroll: true })
  })

async function undo() {
  if (sending.value) return
  sending.value = true
  try {
    const done = await undoLesson(props.row)
    opened.value = true
    toast.add(issueToast('Undo', done))
  } catch (e) {
    const actions = connectGitLab(e, `${location.pathname}${location.search}#${lessonAnchor(props.row.id)}`)
    toast.add({ title: 'The undo was not opened', description: errorMessage(e), color: 'error', duration: 15_000, actions })
  } finally {
    sending.value = false
    asking.value = false
    emit('undone')
  }
}
</script>

<template>
  <ExtLink v-if="row.undo" :href="row.undo.webURL" class="max-tablet:min-h-11" data-lesson-undo-issue>Undo issue #{{ row.undo.iid }}</ExtLink>
  <template v-else-if="offered">
    <UButton v-if="canAct" label="Open an issue to undo it" color="neutral" variant="outline" class="min-h-11 tablet:min-h-0" :disabled="sending" data-lesson-undo @click="ask" />
    <p v-else class="m-0 basis-full text-meta text-(--text-2)" data-lesson-undo-who>{{ who }}</p>
  </template>
  <UModal v-model:open="asking" title="Undo this lesson?" :dismissible="!sending" :ui="{ overlay: 'z-40', content: 'z-40 tablet:max-w-md' }" @after:leave="left">
    <template #body>
      <div class="grid gap-2 text-sm" data-lesson-undo-effect>
        <p class="m-0 font-semibold wrap-anywhere">{{ visible(row.title) }}</p>
        <p class="m-0">{{ effect.asks }}</p>
        <p class="m-0 wrap-anywhere">{{ effect.issue }}</p>
        <p class="m-0">{{ checking ? 'Checking whether it merges by itself…' : effect.merge }}</p>
      </div>
    </template>
    <template #footer>
      <UButton color="neutral" variant="outline" label="Cancel" :disabled="sending" @click="asking = false" />
      <UButton label="Open the issue" :class="primaryButton" :loading="sending" :disabled="sending || checking" data-lesson-undo-confirm @click="undo" />
    </template>
  </UModal>
</template>
