<script setup lang="ts">
// Counts side by side: one row per count, one column per subject (a channel), as a real
// table, so a count of one channel sits on the same line as the same count of the other
// and a screen reader reads each number with its row and column (ui-taste "Counts per
// channel sit side by side"). The caller keeps every row present at zero, so rows do not
// jump while the numbers change.
//
// Every number has a cell of the same width and its unit a cell of its own, so numbers
// line up whatever their unit ("SMS" or "kişi") and a column does not move when a number
// grows (the ux-reviewer's N1, `09-dashboard`). The table is as wide as its labels and
// numbers, not the page, so one subject's numbers stay near their labels (U12).
//
// A `quiet` row qualifies the main row above it (the kinds of "not sent"): indented, at
// regular weight, with no hairline between it and its main row, so the group reads as
// one. A row's note is a muted line right under it, across the whole row, so it does not
// widen the label column. An empty cell (null) is a count the column does not have, such
// as the SMS that went out in the email column.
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
        <th v-for="c in columns" :key="c.key" scope="col" colspan="2" class="ui-count-head">
          {{ c.title }}
        </th>
      </tr>
    </thead>
    <tbody>
      <template v-for="r in rows" :key="r.key">
        <tr
          class="ui-count-row"
          :class="{ 'ui-count-quiet': r.quiet, 'ui-count-noted': r.note }"
          :data-row="r.key"
        >
          <th scope="row" class="ui-count-label">{{ r.label }}</th>
          <template v-for="(cell, i) in r.cells" :key="columns[i]?.key ?? i">
            <td class="ui-count-number t-num">{{ cell ?? '' }}</td>
            <td class="ui-count-unit t-sm t-muted">{{ cell === null ? '' : r.unit }}</td>
          </template>
        </tr>
        <tr v-if="r.note" class="ui-count-note" :data-note-of="r.key">
          <td :colspan="1 + 2 * columns.length">
            <span class="ui-count-note-text t-sm t-muted">{{ r.note }}</span>
          </td>
        </tr>
      </template>
    </tbody>
  </table>
</template>

<style scoped>
/* As wide as its content: a grid parent would stretch it to the column otherwise. */
.ui-count-table {
  border-collapse: collapse;
  justify-self: start;
  max-width: 100%;
}

.ui-count-head {
  font-weight: var(--font-weight-semibold);
  padding: 0 0 var(--space-2) var(--space-6);
  text-align: right;
  white-space: nowrap;
}

/* The label column is as wide as the longest label it may get, so the number columns do
   not move when a row appears mid-run (the ux-reviewer's R1). */
.ui-count-label {
  font-weight: var(--font-weight-medium);
  width: var(--count-label-width);
  padding: var(--space-3) 0;
  text-align: left;
  vertical-align: baseline;
}

.ui-count-number {
  font-size: var(--font-size-figure);
  font-weight: var(--font-weight-semibold);
  line-height: var(--line-height-tight);
  min-width: var(--count-width);
  padding: var(--space-3) 0 var(--space-3) var(--space-6);
  text-align: right;
  vertical-align: baseline;
  white-space: nowrap;
  width: var(--count-width);
}

.ui-count-unit {
  padding: var(--space-3) 0 var(--space-3) var(--space-2);
  text-align: left;
  vertical-align: baseline;
  white-space: nowrap;
}

/* A main row starts a group with a hairline; its quiet rows and notes stay inside it. */
.ui-count-row:not(.ui-count-quiet) {
  border-top: var(--border-width) solid var(--border);
}

tbody > tr:last-child {
  border-bottom: var(--border-width) solid var(--border);
}

/* A row with a note keeps its bottom space for the note's line. */
.ui-count-noted > * {
  padding-bottom: var(--space-1);
}

.ui-count-quiet .ui-count-label {
  font-weight: var(--font-weight-regular);
  padding-left: var(--space-4);
}

.ui-count-quiet > * {
  padding-top: 0;
}

.ui-count-quiet .ui-count-number {
  font-size: var(--font-size-body);
  font-weight: var(--font-weight-regular);
}

.ui-count-note > td {
  padding: 0 0 var(--space-3);
}

/* The note takes the table's width and wraps inside it; it never widens the table. */
.ui-count-note-text {
  display: block;
  min-width: 100%;
  width: 0;
}

.ui-count-quiet + .ui-count-note > td {
  padding-left: var(--space-4);
}

/* On a phone the columns sit closer, so two channels fit beside their labels. */
@media (max-width: 40rem) {
  .ui-count-head,
  .ui-count-number {
    padding-left: var(--space-3);
  }

  .ui-count-label {
    width: auto;
  }
}
</style>
