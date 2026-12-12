<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UCard from '@nuxt/ui/components/Card.vue'
import UCollapsible from '@nuxt/ui/components/Collapsible.vue'
import { computed } from 'vue'
import { useNow } from '../live'
import { pausesLine, pausesSummary } from '../pauses'
import type { MilestoneView } from '../types'
import { whereItStands, type Need } from '../whereItStands'
import LocalText from './LocalText.vue'
import WhereItStandsNeed from './WhereItStandsNeed.vue'

// WhereItStands is the milestone Cockpit's card under the text box (R8 of
// docs/specs/desk-chat-feed.spec.md, Decision 8): the state in one line, the
// top need with its remedy buttons, the other needs as rows that expand to
// the same card and link to their problem page, and the pause totals. It
// replaced the Needs you column; it is not pinned, it scrolls with the page.
const props = defineProps<{ namespace: string; name: string; milestone: MilestoneView }>()

const now = useNow()
const stands = computed(() => whereItStands(props.milestone, now.value))
const pauses = computed(() => pausesSummary(props.milestone.pauses, now.value))

// problemTo: a problem need's page (the server reads issue-<iid>).
const problemTo = (n: Need) => ({
  name: 'problem' as const,
  params: { namespace: props.namespace, name: props.name, iid: String(props.milestone.iid), problem: n.key },
})
</script>

<template>
  <UCard variant="soft" :ui="{ root: 'rounded-(--radius) border border-(--border) bg-(--surface)', body: 'grid min-w-0 gap-3 p-3.5 sm:p-4' }" aria-label="Where it stands" role="region" data-where-it-stands>
    <p class="m-0 min-w-0 text-[14px] font-semibold wrap-anywhere" data-where-line><LocalText :text="stands.line" /></p>
    <template v-if="stands.top">
      <WhereItStandsNeed :namespace="namespace" :name="name" :milestone="milestone" :need="stands.top" />
      <UButton
        v-if="stands.top.kind === 'problem'"
        :to="problemTo(stands.top)"
        color="neutral"
        variant="link"
        size="sm"
        class="justify-self-start px-0"
        trailing-icon="i-lucide-arrow-right"
        label="Open its problem"
        data-need-problem
      />
    </template>
    <ul v-if="stands.rest.length" class="m-0 grid list-none gap-1 p-0" aria-label="Other needs" data-where-rest>
      <li v-for="n in stands.rest" :key="n.key" class="min-w-0 border-t border-(--border) pt-1" :data-where-row="n.key">
        <UCollapsible :ui="{ content: 'grid min-w-0 gap-2 py-2' }">
          <template #default="{ open }">
            <UButton
              color="neutral"
              variant="ghost"
              size="sm"
              block
              class="min-h-11 justify-start text-start tablet:min-h-0"
              :trailing-icon="open ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
              :ui="{ trailingIcon: 'ms-auto' }"
            >
              <span class="min-w-0 wrap-anywhere whitespace-normal"><LocalText :text="n.text" /></span>
            </UButton>
          </template>
          <template #content>
            <WhereItStandsNeed :namespace="namespace" :name="name" :milestone="milestone" :need="n" />
            <UButton
              v-if="n.kind === 'problem'"
              :to="problemTo(n)"
              color="neutral"
              variant="link"
              size="sm"
              class="justify-self-start px-0"
              trailing-icon="i-lucide-arrow-right"
              label="Open its problem"
              data-need-problem
            />
          </template>
        </UCollapsible>
      </li>
    </ul>
    <p v-if="pauses" class="m-0 text-[13px] text-(--text-3)" data-pauses>Pauses: {{ pausesLine(pauses) }}</p>
  </UCard>
</template>
