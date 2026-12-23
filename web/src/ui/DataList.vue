<script setup lang="ts" generic="T extends object">
// One table that stacks on phones (docs/contributing/web-ui.md, "DataList"): below 760 px each
// row is a card and each cell a label and value pair; from the tablet width up
// it is a table. With `scroll` it stays a table at every width and scrolls
// inside its own container, never the page; the container takes the
// keyboard focus, so a keyboard scrolls it too (unless tabbable is false: a
// copy for screen readers only, ChartTable.vue).
import { computed } from 'vue'

export interface DataListColumn {
  key: string
  label: string
  // Classes for the column's cells.
  class?: string
  // numeric: right-aligned in the table, with tabular figures.
  numeric?: boolean
}

const props = withDefaults(
  defineProps<{
    columns: DataListColumn[]
    rows: T[]
    rowKey: (row: T) => string
    scroll?: boolean
    tabbable?: boolean
    // wide: many columns, so the rows stay cards up to the desktop width.
    wide?: boolean
    // expanded: the rows that show the `detail` slot in a full-width row below.
    expanded?: (row: T) => boolean
  }>(),
  // A boolean prop left out is false: tabbable is true unless set.
  { tabbable: true, expanded: undefined },
)

defineSlots<Record<string, (props: { row: T }) => unknown>>()

const stack = computed(() => !props.scroll)

// Where the cards become a table: from the tablet width up, with `wide`
// from the desktop width up.
const tableFrom = {
  tablet: {
    table: 'tablet:table',
    head: 'tablet:table-header-group',
    body: 'tablet:table-row-group',
    row: 'tablet:table-row',
    pad: 'tablet:p-0',
    cell: 'tablet:table-cell',
    cellPad: 'tablet:px-3 tablet:py-1.5',
    right: 'tablet:text-right',
    label: 'tablet:hidden',
  },
  desktop: {
    table: 'desktop:table',
    head: 'desktop:table-header-group',
    body: 'desktop:table-row-group',
    row: 'desktop:table-row',
    pad: 'desktop:p-0',
    cell: 'desktop:table-cell',
    cellPad: 'desktop:px-3 desktop:py-1.5',
    right: 'desktop:text-right',
    label: 'desktop:hidden',
  },
}
const from = computed(() => tableFrom[props.wide ? 'desktop' : 'tablet'])

function value(row: T, key: string): unknown {
  return (row as Record<string, unknown>)[key]
}
</script>

<template>
  <div class="overflow-x-auto" :tabindex="scroll && tabbable ? 0 : undefined">
    <table
      class="w-full border-collapse text-left"
      :class="stack ? ['block', from.table] : 'table min-w-max'"
    >
      <thead :class="stack ? ['hidden', from.head] : ''">
        <tr>
          <th
            v-for="c in columns"
            :key="c.key"
            scope="col"
            class="border-b border-(--border) px-3 py-1.5 text-xs font-medium text-(--text-3)"
            :class="c.numeric ? 'text-right' : 'text-left'"
          >
            {{ c.label }}
          </th>
        </tr>
      </thead>
      <tbody :class="stack ? ['block', from.body] : ''">
        <template v-for="row in rows" :key="rowKey(row)">
          <tr
            class="relative border-b border-(--border) last:border-b-0"
            :class="stack ? ['block px-3 py-2', from.row, from.pad] : ''"
          >
            <td
              v-for="c in columns"
              :key="c.key"
              class="align-top"
              :class="[
                stack
                  ? ['grid min-w-0 grid-cols-[6.5rem_minmax(0,1fr)] items-baseline gap-2 py-1', from.cell, from.cellPad]
                  : 'px-3 py-1.5',
                c.numeric && (stack ? ['tabular-nums', from.right] : 'tabular-nums text-right'),
                c.class,
              ]"
            >
              <span v-if="stack" aria-hidden="true" data-label class="text-xs font-semibold text-(--text-3)" :class="from.label">{{ c.label }}</span>
              <span class="min-w-0 break-words">
                <slot :name="`cell-${c.key}`" :row="row">{{ value(row, c.key) }}</slot>
              </span>
            </td>
          </tr>
          <tr
            v-if="expanded?.(row)"
            class="border-b border-(--border) bg-(--surface-2) last:border-b-0"
            :class="stack ? ['block', from.row] : ''"
          >
            <td :colspan="columns.length" class="px-3 py-1.5" :class="stack ? ['block', from.cell] : ''">
              <!-- w-0 min-w-full: the detail never widens the table, wide content scrolls inside it. -->
              <div class="w-0 min-w-full">
                <slot name="detail" :row="row" />
              </div>
            </td>
          </tr>
        </template>
      </tbody>
    </table>
  </div>
</template>
