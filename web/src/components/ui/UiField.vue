<script setup lang="ts">
import { computed, useId } from 'vue'

// A labelled input or textarea: text, or a date and time with its bounds (`min`,
// `max`), which the browser's own picker shows. The label, hint and error are tied to
// the control with for/id and aria-describedby, and an error sets aria-invalid, so a
// screen reader reads all three. The `meta` slot sits at the label's end, for a counter.
// The `status` slot sits right under the control, after an error and before the hint,
// for what follows the typing (the SMS cost, a length): the number the person watches
// stays next to the text, and the hint, which never changes, comes last (the
// ux-reviewer, 07b).
const {
  label,
  hint,
  error,
  multiline = false,
  rows = 4,
  type = 'text',
  min,
  max,
} = defineProps<{
  label: string
  hint?: string
  error?: string
  multiline?: boolean
  rows?: number
  type?: 'text' | 'datetime-local'
  min?: string
  max?: string
}>()

const model = defineModel<string>({ required: true })

const id = useId()
const hintId = `${id}-hint`
const errorId = `${id}-error`
const describedBy = computed(
  () => [hint ? hintId : '', error ? errorId : ''].filter(Boolean).join(' ') || undefined,
)
</script>

<template>
  <div class="ui-field">
    <div class="ui-field-head">
      <label class="ui-field-label t-label" :for="id">{{ label }}</label>
      <span class="ui-field-meta t-sm t-muted t-num"><slot name="meta" /></span>
    </div>
    <textarea
      v-if="multiline"
      :id="id"
      v-model="model"
      class="ui-field-control ui-field-control--multiline"
      :rows="rows"
      :aria-describedby="describedBy"
      :aria-invalid="error ? 'true' : undefined"
    />
    <input
      v-else
      :id="id"
      v-model="model"
      class="ui-field-control"
      :class="{ 't-num': type !== 'text' }"
      :type="type"
      :min="min"
      :max="max"
      :aria-describedby="describedBy"
      :aria-invalid="error ? 'true' : undefined"
    />
    <p v-if="error" :id="errorId" class="ui-field-error t-sm">{{ error }}</p>
    <slot name="status" />
    <p v-if="hint" :id="hintId" class="t-sm t-muted">{{ hint }}</p>
  </div>
</template>

<style scoped>
.ui-field {
  display: grid;
  gap: var(--space-2);
}

.ui-field-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--space-3);
}

.ui-field-control {
  width: 100%;
  min-height: var(--control-height);
  padding: var(--space-2) var(--space-3);
  border: var(--border-width) solid var(--border-strong);
  border-radius: var(--radius-md);
  background: var(--surface);
  color: var(--text);
  font-size: var(--font-size-body);
  line-height: var(--line-height-body);
  transition: border-color var(--dur-fast) var(--ease-out);
}

/* A date and time needs no more than this; its error and hint keep the full width. */
.ui-field-control[type='datetime-local'] {
  max-width: var(--datetime-width);
}

.ui-field-control--multiline {
  resize: vertical;
}

.ui-field-control[aria-invalid='true'] {
  border-color: var(--danger);
}

.ui-field-error {
  color: var(--danger);
}
</style>
