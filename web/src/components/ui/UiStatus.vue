<script setup lang="ts">
import { computed } from 'vue'
import UiIcon from './UiIcon.vue'
import type { IconName } from './icons'

// A status: an icon and a word in the status colour, on the page itself, with no pill
// or box around it. The same state reads the same everywhere (ui-taste skill).
//
// Its baseline is the word's, not the icon's: a row of a status and text aligned on
// their baselines then puts the words on one line. (An inline flex box takes its
// baseline from its first item; an SVG has none, so its bottom edge would be used and
// the status would sit higher than the text beside it.)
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
    <span v-if="icon" class="ui-status-icon"><UiIcon :name="icon" /></span>
    <span><slot /></span>
  </span>
</template>

<style scoped>
.ui-status {
  display: inline-flex;
  align-items: baseline;
  gap: var(--space-2);
  color: var(--text-muted);
  transition: color var(--dur-base) var(--ease-in-out);
}

/* The icon is centred on the first line of the words, also when they wrap (the
   ux-reviewer's U13, 09-dashboard): its box is one line high, sits at the top, and takes
   no part in the baseline. */
.ui-status-icon {
  align-items: center;
  align-self: flex-start;
  display: flex;
  height: calc(var(--font-size-sm) * var(--line-height-body));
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
