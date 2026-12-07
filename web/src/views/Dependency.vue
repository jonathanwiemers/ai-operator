<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UPageHeader from '@nuxt/ui/components/PageHeader.vue'
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { alertColor } from '../badgeTone'
import { getDependency } from '../client'
import { assessedStale, assessmentAnswers, bumpURL, ciLook, issueURL, noteURL, stateLabel, verdictBadge } from '../dependencies'
import { cost, shortSHA } from '../format'
import { useResource } from '../live'
import { pageHeaderUi } from '../pageHeader'
import Badge from '../components/Badge.vue'
import DependenciesRowMenu from '../components/DependenciesRowMenu.vue'
import ExtLink from '../components/ExtLink.vue'
import RelTime from '../components/RelTime.vue'
import NotFound from './NotFound.vue'

// One Renovate merge request of a project's Dependencies task (Decision 6 of
// "Desk: each Renovate merge request gets its own page"): the header with
// its badges and ⋯ menu, the verdict's reason and where it stands as text
// (tooltips cannot be read on touch), the three answers, the details and
// the queue fix. Titles, answers and reasons are data, rendered as text.
const props = defineProps<{ namespace: string; name: string; mr: string }>()
const { data, error, notFound, loading, reload } = useResource(
  () => [props.namespace, props.name, props.mr],
  ([namespace, name, mr]) => getDependency(namespace, name, mr),
  ['task'],
)
const r = computed(() => data.value?.row)
// An assessment to show: assessed, or left after one, whose verdict stays.
const assessed = computed(() => !!r.value && (r.value.state === 'assessed' || (r.value.state === 'left' && !!r.value.verdict)))
const verdict = computed(() => r.value && verdictBadge(assessed.value ? { ...r.value, state: 'assessed' } : r.value))
const state = computed(() => r.value && stateLabel(r.value))
const ci = computed(() => ciLook(r.value?.pipelineStatus))
const costText = computed(() => (r.value?.costUSD ? cost(r.value.costUSD) : '—'))
</script>

<template>
  <NotFound v-if="notFound" />
  <div v-else class="page">
    <UAlert v-if="error" :color="alertColor('danger')" variant="subtle" class="mt-3" :description="error" />
    <div v-if="loading && !r" class="card empty">Loading…</div>

    <template v-if="r && data && verdict && state">
      <UPageHeader :ui="pageHeaderUi" :title="r.title || `!${r.mr}`">
        <template #headline><span data-dependency-eyebrow>Renovate · {{ data.project.name }}</span></template>
        <template #description>
          <span class="flex flex-wrap items-center gap-x-2 gap-y-1" data-dependency-meta>
            <ExtLink :href="r.webURL" class="font-mono">!{{ r.mr }}</ExtLink>
            <span aria-hidden="true">·</span>
            <Badge :tone="verdict.tone" :data-dependency-verdict="r.mr">{{ verdict.label }}</Badge>
            <span aria-hidden="true">·</span>
            <span class="inline-flex items-center gap-1.5" :data-dependency-state="r.mr">
              <Badge :tone="state.tone">{{ state.label }}</Badge>
              <RouterLink v-if="state.link?.to" :to="state.link.to" class="underline-offset-2 hover:underline">{{ state.link.text }}</RouterLink>
              <ExtLink v-else-if="state.link?.href" :href="state.link.href" class="font-mono">{{ state.link.text }}</ExtLink>
              <span v-else-if="state.link" class="font-mono">{{ state.link.text }}</span>
            </span>
            <span aria-hidden="true">·</span>
            <span class="inline-flex items-center gap-1.5">CI <Badge :tone="ci.tone">{{ ci.label }}</Badge></span>
            <template v-if="r.assessedAt">
              <span aria-hidden="true">·</span>
              <span>assessed <RelTime :time="r.assessedAt" /></span>
            </template>
            <span aria-hidden="true">·</span>
            <span>{{ costText }}</span>
          </span>
        </template>
        <template #links>
          <UButton :to="r.webURL" target="_blank" color="neutral" variant="outline" size="sm" icon="i-lucide-external-link">Open on GitLab</UButton>
          <DependenciesRowMenu :row="r" :project="data.project" @done="reload" />
        </template>
      </UPageHeader>

      <div class="grid gap-1 text-[13px] text-(--text-2) [overflow-wrap:anywhere]" data-dependency-notes>
        <p v-if="assessed && verdict.hint" class="m-0">{{ verdict.hint }}</p>
        <p v-if="state.hint || (r.state === 'left' && r.leftAt)" class="m-0" data-dependency-state-hint>
          <template v-if="state.hint">{{ state.hint }}</template><template v-if="r.state === 'left' && r.leftAt">{{ state.hint ? ', left' : 'Left' }} <RelTime :time="r.leftAt" /></template>
        </p>
      </div>

      <section v-if="assessed" class="section grid gap-4" aria-label="Assessment" data-dependency-answers>
        <div v-for="x in assessmentAnswers(r)" :key="x.q">
          <h2 class="mb-1">{{ x.q }}</h2>
          <p class="m-0 max-w-[72ch] text-sm [overflow-wrap:anywhere] whitespace-pre-line">{{ x.a || '—' }}</p>
        </div>
      </section>
      <section v-else class="section" data-dependency-unassessed>
        <h2>Assessment</h2>
        <p class="m-0 flex flex-wrap items-center gap-2 text-sm">
          <Badge :tone="verdict.tone">{{ verdict.label }}</Badge>
          <span class="max-w-[72ch] [overflow-wrap:anywhere]">{{ r.reason || 'The assessment has not run.' }}</span>
        </p>
      </section>

      <section class="section">
        <h2>Details</h2>
        <dl class="dl-grid" data-dependency-details>
          <div><dt>Author</dt><dd>{{ r.author || '—' }}</dd></div>
          <div><dt>Branch</dt><dd class="font-mono">{{ r.sourceBranch || '—' }}</dd></div>
          <div><dt>Head</dt><dd class="font-mono">{{ shortSHA(r.headSHA) }}</dd></div>
          <div>
            <dt>Assessed head</dt>
            <dd>
              <span class="font-mono">{{ shortSHA(r.assessedSHA) }}</span>
              <span v-if="assessedStale(r)" class="ms-2 text-(--text-3)" data-dependency-stale>older than the head</span>
            </dd>
          </div>
          <div>
            <dt>Extra bumps</dt>
            <dd data-dependency-bumps>
              <template v-if="!r.extraBumps?.length">none</template>
              <span v-for="b in r.extraBumps" :key="b.name" class="block">
                {{ b.name }} {{ b.from }} → {{ b.to }}
                <ExtLink v-if="b.mr" :href="bumpURL(r.webURL, b.mr)" class="font-mono">!{{ b.mr }}</ExtLink>
              </span>
            </dd>
          </div>
          <div><dt>Estimated lines of a fix</dt><dd>{{ r.estimatedLines ?? '—' }}</dd></div>
          <div v-if="noteURL(r.webURL, r.noteID)">
            <dt>Assessment note</dt>
            <dd><ExtLink :href="noteURL(r.webURL, r.noteID)" data-dependency-note>note on !{{ r.mr }}</ExtLink></dd>
          </div>
          <div><dt>Cost</dt><dd>{{ costText }}</dd></div>
        </dl>
      </section>

      <section v-if="r.handedOver" class="section">
        <h2>Queue fix</h2>
        <dl class="dl-grid" data-dependency-queue>
          <div>
            <dt>Queue issue</dt>
            <dd>
              <ExtLink v-if="r.issue" :href="issueURL(r.webURL, r.issue)" class="font-mono">#{{ r.issue }}</ExtLink>
              <template v-else>—</template>
            </dd>
          </div>
          <div>
            <dt>Extra bumps handed over</dt>
            <dd>
              <template v-if="!r.handedOver.extraBumps?.length">none</template>
              <span v-for="b in r.handedOver.extraBumps" :key="b.name" class="block">{{ b.name }} {{ b.from }} → {{ b.to }}</span>
            </dd>
          </div>
          <div><dt>Go ahead by</dt><dd>{{ r.handedOver.acceptedBy || r.acceptedBy || '—' }}</dd></div>
          <div v-if="r.handover === 'waiting' && r.waitingReason"><dt>Hold reason</dt><dd>{{ r.waitingReason }}</dd></div>
        </dl>
      </section>
    </template>
  </div>
</template>

<style scoped>
/* Two columns of label and value, one below 760 px. */
.dl-grid {
  display: grid;
  gap: 12px 24px;
  margin: 0;
  font-size: 13px;
  overflow-wrap: anywhere;
}
@media (min-width: 760px) {
  .dl-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
.dl-grid dt {
  font-weight: 600;
  color: var(--text-3);
}
.dl-grid dd {
  margin: 0;
}
</style>
