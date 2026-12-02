<script setup lang="ts" generic="T extends string">
import { useId } from 'vue'

// One choice of what happens, such as when a send starts, as radio rows: a decision, not
// a view switch, so it does not look like UiSegmented, which only changes what is shown
// (the ux-reviewer's U8, B-1). Native inputs in their labels inside a fieldset named by
// `legend`, so the keyboard moves between them with the arrow keys and a screen reader
// reads the question (NFR-A11Y-01). The mark takes the accent colour, the browser's own
// drawing, like UiCheckbox's box. The legend is hidden when a section title above
// already asks the question.
const {
  legend,
  options,
  hideLegend = false,
} = defineProps<{
  legend: string
  options: readonly { value: T; label: string }[]
  hideLegend?: boolean
}>()

const model = defineModel<T>({ required: true })
const name = useId()
</script>

<template>
  <fieldset class="ui-radio-group">
    <legend :class="hideLegend ? 'visually-hidden' : 't-label'">{{ legend }}</legend>
    <label v-for="o in options" :key="o.value" class="ui-radio">
      <input v-model="model" class="ui-radio-input" type="radio" :name="name" :value="o.value" />
      <span class="ui-radio-label">{{ o.label }}</span>
    </label>
  </fieldset>
</template>

<style scoped>
.ui-radio-group {
  display: grid;
  margin: 0;
  padding: 0;
  border: 0;
}

.ui-radio {
  align-items: baseline;
  display: grid;
  gap: 0 var(--space-3);
  grid-template-columns: auto minmax(0, 1fr);
  max-width: var(--measure);
  padding: var(--space-2) 0;
  cursor: pointer;
}

/* Drawn with the tokens, not the browser's: the browser's dark theme fills an unselected
   radio with grey, which reads as a second "on" (the ux-reviewer's N6). An empty ring,
   and the selected one with the accent's ring and dot, in both themes. */
.ui-radio-input {
  appearance: none;
  display: grid;
  place-content: center;
  width: var(--icon-size);
  height: var(--icon-size);
  margin: 0;
  border: var(--border-width) solid var(--border-strong);
  border-radius: var(--radius-pill);
  background: var(--surface);
  align-self: center;
  cursor: pointer;
  transition: border-color var(--dur-fast) var(--ease-out);
}

.ui-radio-input::before {
  content: '';
  width: calc(var(--icon-size) / 2);
  height: calc(var(--icon-size) / 2);
  border-radius: var(--radius-pill);
  background: var(--primary);
  transform: scale(0);
  transition: transform var(--dur-fast) var(--ease-out);
}

.ui-radio-input:checked {
  border-color: var(--primary);
}

.ui-radio-input:checked::before {
  transform: scale(1);
}

.ui-radio-label {
  font-size: var(--font-size-figure);
}
</style>
