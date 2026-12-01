<script setup lang="ts">
// Counts side by side: one row per count, one column per subject (a channel), as a real
// table, so a count of one channel sits on the same line as the same count of the other
// and a screen reader reads each number with its row and column (ui-taste "Counts per
// channel sit side by side"). The caller keeps every row present at zero, so rows do not
// jump while the numbers change.
//
// A `quiet` row qualifies the main row above it (the kinds of "not sent"): indented, at
// regular weight, with no hairline between it and its main row, so the group reads as
// one. A row's note is a muted line under its label. An empty cell (null) is a count the
// column does not have, such as the SMS that went out in the email column.
export interface CountColumn {
  key: string
  title: string
}

export interface CountRow {
  key: string
  label: string
  note?: string
  quiet?: boolean
  /** One per column, already formatted (tr-TR); null where the column has no such count. */
  cells: (string | null)[]
  unit: string
}

const { caption, columns, rows } = defineProps<{
  caption: string
  columns: readonly CountColumn[]
  rows: readonly CountRow[]
}>()
</script>

<template>
  <table class="ui-count-table">
    <caption class="visually-hidden">
      {{
        caption
      }}
    </caption>
    <thead>
      <tr>
        <td class="ui-count-corner" />
        <th v-for="c in columns" :key="c.key" scope="col" class="ui-count-head">
          {{ c.title }}
        </th>
      </tr>
    </thead>
    <tbody>
      <tr v-for="r in rows" :key="r.key" :class="{ 'ui-count-quiet': r.quiet }">
        <th scope="row" class="ui-count-row-head">
          <div class="ui-count-name">
            <span class="ui-count-label">{{ r.label }}</span>
            <span v-if="r.note" class="t-sm t-muted">{{ r.note }}</span>
          </div>
        </th>
        <td v-for="(cell, i) in r.cells" :key="columns[i]?.key ?? i" class="ui-count-cell">
          <span v-if="cell !== null" class="ui-count-value">
            <span class="ui-count-number t-num">{{ cell }}</span>
            <span class="t-sm t-muted">{{ r.unit }}</span>
          </span>
        </td>
      </tr>
    </tbody>
  </table>
</template>

<style scoped>
.ui-count-table {
  border-collapse: collapse;
  max-width: var(--measure);
  width: 100%;
}

.ui-count-head {
  font-weight: var(--font-weight-semibold);
  padding: 0 0 var(--space-2) var(--space-6);
  text-align: right;
  white-space: nowrap;
}

.ui-count-row-head {
  font-weight: var(--font-weight-regular);
  padding: var(--space-3) 0;
  text-align: left;
  vertical-align: baseline;
}

.ui-count-name {
  display: grid;
  gap: var(--space-1);
}

.ui-count-label {
  font-weight: var(--font-weight-medium);
}

.ui-count-cell {
  padding: var(--space-3) 0 var(--space-3) var(--space-6);
  text-align: right;
  vertical-align: baseline;
  white-space: nowrap;
}

/* A number and its unit, apart as in UiFigure. */
.ui-count-value {
  align-items: baseline;
  display: inline-flex;
  gap: var(--space-2);
}

.ui-count-number {
  font-size: var(--font-size-figure);
  font-weight: var(--font-weight-semibold);
  line-height: var(--line-height-tight);
}

/* A main row starts a group with a hairline; its quiet rows stay inside the group. */
tbody tr:not(.ui-count-quiet) {
  border-top: var(--border-width) solid var(--border);
}

tbody tr:last-child {
  border-bottom: var(--border-width) solid var(--border);
}

.ui-count-quiet .ui-count-row-head {
  padding: 0 0 var(--space-3) var(--space-4);
}

.ui-count-quiet .ui-count-label {
  font-weight: var(--font-weight-regular);
}

.ui-count-quiet .ui-count-cell {
  padding-top: 0;
}

.ui-count-quiet .ui-count-number {
  font-size: var(--font-size-body);
  font-weight: var(--font-weight-regular);
}
</style>
