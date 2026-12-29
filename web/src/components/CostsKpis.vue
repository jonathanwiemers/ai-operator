<script setup lang="ts">
// The key figures of the Metrics page's Cost tab (docs/contributing/web-ui.md,
// "Metrics page"): the known cost with the period before, the month to date,
// and what was metered.
import { computed } from 'vue'
import { changeLabel, costChange, monthToDate, reachesBefore } from '../costs'
import { cost, dateLabel, plural, tokenCount } from '../format'
import type { CostsView } from '../generated/views'
import { shareLabel, spendTokens, spendUSD, tokenBreakdown, unmeteredNote } from '../spend'
import StatTile from './StatTile.vue'

const props = defineProps<{ costs: CostsView }>()

const totals = computed(() => props.costs.totals)
const history = computed(() => reachesBefore(props.costs))
const change = computed(() => (history.value ? changeLabel(costChange(props.costs.totals, props.costs.previous)) : ''))
const month = computed(() => monthToDate(props.costs.month))
const monthChange = computed(() => changeLabel(month.value.change))
</script>

<template>
  <div>
    <!-- As many tiles as fit, six in one row on desktop. -->
    <div class="stat-tiles desktop:grid-cols-6" data-costs-kpis>
      <StatTile label="Known cost" :sub="change ? `${change} vs the period before` : 'no previous cost to compare'" data-kpi="cost">
        <span :class="{ italic: !totals.costKnown }">{{ spendUSD(totals) }}</span>
      </StatTile>
      <StatTile
        label="Month to date"
        :sub="`${month.previous.costKnown ? cost(month.previous.costUSD) : 'n/a'} the same days last month${monthChange ? ` (${monthChange})` : ''}`"
        data-kpi="month"
      >
        <span :class="{ italic: !month.current.costKnown }">{{ month.current.costKnown ? cost(month.current.costUSD) : 'n/a' }}</span>
      </StatTile>
      <StatTile label="Calls" :value="totals.calls" :sub="totals.subagentCalls ? `${totals.subagentCalls} subagent` : undefined" data-kpi="calls" />
      <StatTile
        label="Metered tokens"
        :value="tokenCount(spendTokens(totals))"
        :sub="`${tokenCount(totals.inputTokens)} in · ${tokenCount(totals.outputTokens)} out`"
        :title="tokenBreakdown(totals)"
        data-kpi="tokens"
      />
      <StatTile
        label="Cache-read share"
        :value="shareLabel(costs.cacheReadShare)"
        :sub="history && costs.previous.calls ? `${shareLabel(costs.previousCacheReadShare)} the period before` : undefined"
        title="Cache reads of all input tokens (input, cache read and cache write)"
        data-kpi="cache"
      />
      <StatTile
        label="Unknown cost"
        :value="`${totals.unknownCalls} ${plural(totals.unknownCalls, 'call')}`"
        title="Calls without a reported or estimated cost are not in the sum"
        data-kpi="unknown"
      >
        <template v-if="unmeteredNote(totals)" #sub>
          <span title="Calls that report neither a cost nor tokens (cursor's model auto)">{{ unmeteredNote(totals) }}</span>
        </template>
      </StatTile>
    </div>
    <p v-if="costs.researchSince" class="faint mt-2" data-costs-research>
      Research counted since {{ dateLabel(costs.researchSince) }}
    </p>
  </div>
</template>
