<script setup lang="ts">
// A checkbox with its label, and on the right an optional figure (`meta`), such as the
// count of a channel: the row reads like a UiFigure that can be turned on and off. The
// `note` slot is a muted line under the label, such as the count seen before a recount.
// A native input inside its label, so the whole row toggles it and the keyboard reaches
// it in order (NFR-A11Y-01). The box takes the accent colour, the browser's own drawing.
const { label } = defineProps<{ label: string }>()

const model = defineModel<boolean>({ required: true })
</script>

<template>
  <label class="ui-checkbox">
    <input v-model="model" class="ui-checkbox-input" type="checkbox" />
    <span class="ui-checkbox-label">{{ label }}</span>
    <span v-if="$slots.meta" class="ui-checkbox-meta"><slot name="meta" /></span>
    <span v-if="$slots.note" class="ui-checkbox-note t-sm t-muted"><slot name="note" /></span>
  </label>
</template>

<style scoped>
.ui-checkbox {
  align-items: baseline;
  display: grid;
  gap: 0 var(--space-3);
  grid-template-columns: auto minmax(0, 1fr) auto;
  max-width: var(--measure);
  padding: var(--space-2) 0;
  cursor: pointer;
}

.ui-checkbox-input {
  width: var(--icon-size);
  height: var(--icon-size);
  margin: 0;
  accent-color: var(--primary);
  /* The box sits on the label's first line. */
  align-self: center;
}

.ui-checkbox-label {
  font-size: var(--font-size-figure);
}

.ui-checkbox-meta {
  text-align: right;
}

/* Under the label, beside the box's column. */
.ui-checkbox-note {
  grid-column: 2 / -1;
}
</style>
