<script setup lang="ts" generic="T extends string">
// A small group of toggle buttons for one choice that changes what is shown, such as the
// recipient a message is rendered for. Each is a native button with aria-pressed
// (NFR-A11Y-01), inside a group named by `label`. The pressed one carries the text colour
// on the raised surface; the accent stays for the primary action and the current step.
const { label, options } = defineProps<{
  label: string
  options: readonly { value: T; label: string }[]
}>()

const model = defineModel<T>({ required: true })
</script>

<template>
  <div class="ui-segmented" role="group" :aria-label="label">
    <button
      v-for="o in options"
      :key="o.value"
      type="button"
      class="ui-segmented-option t-sm"
      :aria-pressed="model === o.value ? 'true' : 'false'"
      @click="model = o.value"
    >
      {{ o.label }}
    </button>
  </div>
</template>

<style scoped>
.ui-segmented {
  display: inline-flex;
  flex-wrap: wrap;
  gap: var(--space-1);
  padding: var(--space-1);
  border: var(--border-width) solid var(--border);
  border-radius: var(--radius-md);
  background: var(--surface-2);
}

.ui-segmented-option {
  padding: var(--space-1) var(--space-3);
  border: var(--border-width) solid transparent;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-muted);
  font: inherit;
  cursor: pointer;
  transition:
    background-color var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out);
}

.ui-segmented-option:hover {
  color: var(--text);
}

.ui-segmented-option[aria-pressed='true'] {
  border-color: var(--border);
  background: var(--surface);
  color: var(--text);
  font-weight: var(--font-weight-medium);
}
</style>
