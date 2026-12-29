<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, ref } from 'vue'
import type { LessonRow } from '../generated/views'
import { chanceText, changedTexts, countedText, resultFigures, untilText } from '../lessonResults'
import { visible } from '../lessons'
import { useNow } from '../live'
import ExtLink from './ExtLink.vue'
import LessonEvidenceList from './LessonEvidenceList.vue'
import LessonText from './LessonText.vue'
import LessonUndo from './LessonUndo.vue'
import LessonWeeks from './LessonWeeks.vue'

// LessonResult is the open row of a lesson in Results: what is counted, before
// and after, how sure that is, the weeks, what else changed, what the runs
// marked, and the change and its why, both closed. A dismissed or expired
// proposal has no figures: its reason, change and why. All texts of an agent
// or an owner are plain, with hidden characters written out.
const props = defineProps<{ row: LessonRow; canAct: boolean }>()
const emit = defineEmits<{ undone: [] }>()
const now = useNow()
const accepted = computed(() => props.row.state === 'accepted')
const figures = computed(() => resultFigures(props.row))
const chance = computed(() => [chanceText(props.row), untilText(props.row, now.value)].filter(Boolean).join(' '))
const changed = computed(() => props.row.changed && changedTexts(props.row.changed, now.value))
const weeks = computed(() => (props.row.counts?.unit === 'issues' ? props.row.counts.weeks : []))
const change = ref(false)
const why = ref(false)
const link = 'min-h-11 px-0 text-(--link) tablet:min-h-0'
const label = 'm-0 text-xs font-semibold text-(--text-3)'
</script>

<template>
  <template v-if="accepted">
    <p class="m-0 min-w-0 wrap-anywhere" data-lesson-counted>
      <template v-for="(p, n) in countedText(row)" :key="n"><code v-if="p.code" class="font-mono text-xs">{{ p.text }}</code><template v-else>{{ p.text }}</template></template>
    </p>
    <div class="grid min-w-0 gap-x-10 gap-y-3 tablet:grid-cols-2">
      <div class="grid min-w-0 content-start gap-2">
        <dl v-if="figures.length" class="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-1" data-lesson-figures>
          <template v-for="f in figures" :key="f.label">
            <dt class="text-(--text-2)">{{ f.label }}</dt>
            <dd class="m-0 tabular-nums"><strong>{{ f.share }}</strong>{{ ' ' }}<span class="text-(--text-2)">{{ f.text }}</span></dd>
          </template>
        </dl>
        <p class="m-0 text-meta text-(--text-2)" data-lesson-chance>{{ chance }}</p>
      </div>
      <LessonWeeks v-if="weeks.length" :weeks="weeks" :live-at="row.liveAt" />
    </div>
    <div v-if="changed" class="grid min-w-0 gap-1 text-meta" data-lesson-changed>
      <p :class="label">Also changed around then</p>
      <ul v-if="changed.length" class="m-0 grid list-none gap-0.5 p-0" aria-label="Also changed around then">
        <li v-for="(text, n) in changed" :key="n" class="wrap-anywhere">{{ text }}</li>
      </ul>
      <p class="m-0 text-(--text-2)">{{ changed.length ? '' : 'Nothing else changed in the project. ' }}The figure shows that a problem became rarer or more frequent, not why.</p>
    </div>
    <div v-if="row.marked?.length" class="grid min-w-0 gap-1" data-lesson-marked>
      <p :class="label">Marked by the weekly runs as the same problem</p>
      <LessonEvidenceList :evidence="row.marked" label="Marked evidence" />
    </div>
    <div class="flex flex-wrap items-center gap-x-5 gap-y-1">
      <LessonUndo :row="row" :can-act="canAct" @undone="emit('undone')" />
      <UButton color="neutral" variant="link" :class="link" :aria-expanded="change" data-lesson-show-change @click="change = !change">The change</UButton>
      <UButton color="neutral" variant="link" :class="link" :aria-expanded="why" data-lesson-show-why @click="why = !why">Why and evidence</UButton>
      <ExtLink v-if="row.issue" :href="row.issue.webURL" class="max-tablet:min-h-11" data-lesson-issue>Issue #{{ row.issue.iid }}</ExtLink>
    </div>
    <LessonText v-if="change" :row="row" part="change" />
    <LessonText v-if="why" :row="row" part="why" />
  </template>
  <template v-else>
    <p v-if="row.reason" class="m-0 min-w-0 whitespace-pre-wrap wrap-anywhere" data-lesson-reason>Reason: {{ visible(row.reason) }}</p>
    <p v-else class="m-0" data-lesson-reason>{{ row.state === 'expired' ? 'Nobody decided within 30 days.' : 'No reason was given.' }}</p>
    <LessonText :row="row" />
  </template>
</template>
