<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import UPageHeader from '@nuxt/ui/components/PageHeader.vue'
import { computed, defineAsyncComponent, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { alertColor } from '../badgeTone'
import { getInbox, getMilestones, getOverview, getProjects } from '../client'
import ContextLayout from '../components/ContextLayout.vue'
import Cockpit from '../components/cockpit/Cockpit.vue'
import InboxList from '../components/InboxList.vue'
import MilestoneSections from '../components/MilestoneSections.vue'
import NowRail from '../components/NowRail.vue'
import OverviewPanel from '../components/OverviewPanel.vue'
import ProjectCards from '../components/ProjectCards.vue'
import { useNow, useResource } from '../live'
import { nowStripText, overviewNowAndNext } from '../nowAndNext'
import { pageHeaderUi } from '../pageHeader'
import { projectCards, stateFilter, type StateKind } from '../projectCards'
import { shownState } from '../projectState'
import RouteTabs from '../ui/RouteTabs.vue'
import { dashboardAlias, dashboardTabFromRoute, dashboardTabs, tabQuery, type DashboardTab } from '../streamTabs'
import SwipeTabs from '../ui/SwipeTabs.vue'

// The dashboard at /: Projects, the default (R5 of "Desk: Milestones and
// Issues first, a Timeline tab, and what each project builds"), Timeline
// (?tab=timeline) and Cockpit (?tab=cockpit, R16 of "Desk: the Cockpit").
// Projects is one card per project (ProjectCards: what it builds now, what
// comes next, whether it needs you), the idle ones in one line, then
// Recently done across projects. The Cockpit pins the Inbox's open items of
// all projects (InboxList, each a link to its card in the milestone
// Cockpit; nothing is answered here, D6), then the stream across projects
// (merges and milestone state shown, the rest folded per project); no
// composer (D9). The sidebar is Now & next per project with the summary and
// spend tiles and the engine meters (OverviewPanel, R10 of "Desk: the
// Cockpit newest first by issue"): a column from 1180 px that collapses to
// a rail with the counts, below a slide-over that the Now strip under the
// header opens, as on a milestone page. The Timeline tab is only the
// Timeline across projects. An old ?tab=activity or stream opens the
// Cockpit, ?tab=overview Projects (dashboardAlias).
const route = useRoute()
const router = useRouter()
const tab = computed(() => dashboardTabFromRoute(route.query.tab))
// A tab's link, for the tab row and its swipe surface.
const tabTo = (id: DashboardTab) => ({ query: tabQuery(route.query, id, dashboardTabs) })
watch(
  () => route.query,
  (query) => {
    const next = dashboardAlias(query)
    if (next) void router.replace({ query: next, hash: route.hash })
  },
  { immediate: true },
)

// The Timeline loads in its own chunk, out of the initial bundle (D667-P1).
const OverviewTimeline = defineAsyncComponent(() => import('../components/OverviewTimeline.vue'))
const overview = useResource(() => 'overview', () => getOverview(), ['project', 'task'], 'lists')
const inbox = useResource(() => 'inbox', () => getInbox(), ['project', 'task', 'plan'])
const now = useNow()

// The Projects tab's sources load only while it is shown (D899-P1).
const onProjects = computed(() => tab.value === 'projects')
const projects = useResource(() => (onProjects.value ? 'projects' : null), () => getProjects(), ['project', 'task'], 'lists')
const milestones = useResource(() => (onProjects.value ? 'open' : null), () => getMilestones({ state: 'open' }), ['project', 'task'])
const cards = computed(() =>
  projects.data.value && milestones.data.value
    ? projectCards(
        // At now: a command that turns slow moves its project between the counts.
        projects.data.value.map((p) => ({ ...p, state: shownState(p.state, now.value) })),
        milestones.data.value.milestones,
        overview.data.value?.working ?? [],
      )
    : null,
)
// The state whose projects are shown, in the URL (?state=slow); null: all.
const filter = computed(() => stateFilter(route.query.state))
const setFilter = (state: StateKind | null) => void router.replace({ query: { ...route.query, state: state ?? undefined } })
const cardsError = computed(() => projects.error.value ?? milestones.error.value)
const counts = computed(() => (overview.data.value ? overviewNowAndNext(overview.data.value.working, now.value).counts : null))
const nowStrip = computed(() => (counts.value ? nowStripText(counts.value) : 'Now & next'))

const panelOpen = ref(false)
const panelOpener = ref<HTMLElement | null | false>(null)
function openPanel(e: MouseEvent) {
  panelOpener.value = e.currentTarget as HTMLElement
  panelOpen.value = true
}
// followPanel: a link in the sidebar was followed: the slide-over closes and
// focus stays at what the link opened.
function followPanel() {
  panelOpener.value = false
  panelOpen.value = false
}
</script>

<template>
  <ContextLayout
    v-model:open="panelOpen"
    title="Now & next"
    description="What runs, waits and comes next in every project, the spend and the engines' usage"
    :opener="panelOpener"
    collapsible
  >
    <template v-if="counts" #rail><NowRail :counts="counts" /></template>
    <template #default="{ sheet }">
      <!-- The header, the Now strip (below 1180 px) and the tab row, then
           the tab, which scrolls. -->
      <div class="flex min-h-0 min-w-0 flex-col">
        <div class="px-4 pt-3.5 tablet:px-7">
          <UPageHeader title="Overview" :ui="pageHeaderUi" />
          <UButton
            v-if="sheet"
            color="neutral"
            variant="soft"
            size="sm"
            block
            icon="i-lucide-activity"
            trailing-icon="i-lucide-chevron-right"
            class="mb-2 min-h-11 justify-start tablet:min-h-0"
            :label="nowStrip"
            :aria-label="`Now & next: ${nowStrip}`"
            aria-haspopup="dialog"
            :aria-expanded="panelOpen"
            :ui="{ label: 'truncate', trailingIcon: 'ms-auto' }"
            data-panel-open="now"
            data-now-strip
            @click="openPanel"
          />
          <RouteTabs :tabs="dashboardTabs" :active="tab" :to="tabTo" />
        </div>

        <!-- The swipe surface keeps the column: each tab stays its own
             scroller; the Timeline scrolls sideways, so swipes there do
             nothing. -->
        <SwipeTabs :tabs="dashboardTabs" :active="tab" :to="tabTo">
          <div v-if="tab === 'projects'" data-scroll="page" class="min-h-0 flex-1 overflow-y-auto px-4 pt-4 pb-10 tablet:px-7">
            <section class="section !mt-0" aria-labelledby="overview-projects-head">
              <h2 id="overview-projects-head" class="sr-only">Projects</h2>
              <UAlert v-if="cardsError" :color="alertColor('danger')" variant="subtle" :description="cardsError" data-project-cards-error />
              <div v-else-if="!cards" class="empty">Loading…</div>
              <UEmpty v-else-if="!projects.data.value?.length" icon="i-lucide-folder" title="No project yet." variant="naked" size="sm" />
              <ProjectCards v-else :cards="cards.cards" :idle="cards.idle" :filter="filter" @filter="setFilter" />
            </section>
            <MilestoneSections done-only />
          </div>

          <div v-else-if="tab === 'timeline'" data-scroll="page" class="min-h-0 flex-1 overflow-y-auto px-4 pt-4 pb-10 tablet:px-7">
            <section class="section" aria-labelledby="overview-timeline-head">
              <h2 id="overview-timeline-head" class="text-base">Timeline</h2>
              <!-- The load error shows here too: below 1180 px the panel's copy is in a closed sheet. -->
              <UAlert v-if="overview.error.value" :color="alertColor('danger')" variant="subtle" :description="overview.error.value" />
              <div v-if="overview.loading.value && !overview.data.value" class="empty">Loading…</div>
              <OverviewTimeline v-else-if="overview.data.value?.history" />
              <UAlert
                v-else-if="overview.data.value"
                :color="alertColor('info')"
                variant="subtle"
                description="Done milestones and spend need the research database."
                data-timeline-no-history
              />
            </section>
          </div>

          <div v-else data-scroll="page" class="min-h-0 flex-1 overflow-y-auto px-4 pt-[18px] pb-10 tablet:px-7">
            <Cockpit :scope="{}">
              <template #pinned>
                <UAlert v-if="inbox.error.value" :color="alertColor('danger')" variant="subtle" :description="inbox.error.value" />
                <div v-if="inbox.loading.value && !inbox.data.value" class="empty">Loading…</div>
                <UEmpty
                  v-else-if="inbox.data.value && !inbox.data.value.items.length"
                  icon="i-lucide-inbox"
                  title="Nothing needs you."
                  variant="naked"
                  size="sm"
                />
                <InboxList v-else-if="inbox.data.value" :items="inbox.data.value.items" />
              </template>
            </Cockpit>
          </div>
        </SwipeTabs>
      </div>
    </template>
    <template #panel="{ sheet }">
      <OverviewPanel
        :overview="overview.data.value"
        :error="overview.error.value ?? undefined"
        :loading="overview.loading.value"
        :sheet="sheet"
        @follow="followPanel"
      />
    </template>
  </ContextLayout>
</template>
