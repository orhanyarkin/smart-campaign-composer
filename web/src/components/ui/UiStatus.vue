<script setup lang="ts">
import { computed } from 'vue'
import UiIcon from './UiIcon.vue'
import type { IconName } from './icons'

// A status: an icon and a word in the status colour, on the page itself, with no pill
// or box around it. The same state reads the same everywhere (ui-taste skill).
export type StatusTone = 'neutral' | 'info' | 'success' | 'warning' | 'danger'

const { tone = 'neutral' } = defineProps<{ tone?: StatusTone }>()

const TONE_ICONS: Record<StatusTone, IconName | null> = {
  neutral: null,
  info: 'info',
  success: 'circle-check',
  warning: 'triangle-alert',
  danger: 'circle-x',
}
const icon = computed(() => TONE_ICONS[tone])
</script>

<template>
  <span class="ui-status t-sm" :class="`ui-status--${tone}`">
    <UiIcon v-if="icon" :name="icon" />
    <span><slot /></span>
  </span>
</template>

<style scoped>
.ui-status {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2);
  color: var(--text-muted);
  transition: color var(--dur-base) var(--ease-in-out);
}

.ui-status--info {
  color: var(--info);
}

.ui-status--success {
  color: var(--success);
}

.ui-status--warning {
  color: var(--warning);
}

.ui-status--danger {
  color: var(--danger);
}
</style>
