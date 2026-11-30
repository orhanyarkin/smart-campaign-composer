<script setup lang="ts">
import UiIcon from './UiIcon.vue'

// Secondary information, closed by default (ui-taste "Primary and secondary
// information"): how a number was counted, what was checked, the attempts. A native
// <details>, so it opens from the keyboard and screen readers announce its state
// without any script. The summary defaults to "Ayrıntılar".
const { summary = 'Ayrıntılar' } = defineProps<{ summary?: string }>()
</script>

<template>
  <details class="ui-details">
    <summary class="ui-details-summary t-sm">
      <UiIcon name="chevron-right" />
      <span>{{ summary }}</span>
    </summary>
    <div class="ui-details-body t-sm t-muted">
      <slot />
    </div>
  </details>
</template>

<style scoped>
.ui-details {
  max-width: var(--measure);
}

.ui-details-summary {
  display: inline-flex;
  align-items: baseline;
  gap: var(--space-1);
  color: var(--text-muted);
  cursor: pointer;
  list-style: none;
}

.ui-details-summary::-webkit-details-marker {
  display: none;
}

.ui-details-summary:hover {
  color: var(--text);
}

.ui-details-summary > :deep(.ui-icon) {
  align-self: center;
  transition: transform var(--dur-fast) var(--ease-out);
}

.ui-details[open] > .ui-details-summary > :deep(.ui-icon) {
  transform: rotate(90deg);
}

.ui-details-body {
  display: grid;
  gap: var(--space-1);
  padding-top: var(--space-2);
  /* The text lines up with the summary's words, past the chevron. */
  padding-left: calc(var(--icon-size) + var(--space-1));
}

.ui-details-body :deep(p) {
  margin: 0;
}
</style>
