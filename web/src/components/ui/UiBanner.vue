<script setup lang="ts">
import { computed } from 'vue'
import UiIcon from './UiIcon.vue'
import type { IconName } from './icons'

// A message that stops or changes the flow, such as unsupported criteria in a brief, or
// a warning before an action that deletes work. It is the one tinted, framed block on a
// page, so keep it for what blocks the marketer or costs them work. The title is a
// sentence and ends with a period (ui-taste "Writing for the marketer"). A danger or
// warning banner is role="alert" and is read at once; info is role="status".
export type BannerTone = 'info' | 'warning' | 'danger'

const { tone = 'info', title } = defineProps<{ tone?: BannerTone; title: string }>()

const TONE_ICONS: Record<BannerTone, IconName> = {
  info: 'info',
  warning: 'triangle-alert',
  danger: 'circle-x',
}
const icon = computed(() => TONE_ICONS[tone])
const role = computed(() => (tone === 'info' ? 'status' : 'alert'))
</script>

<template>
  <div class="ui-banner" :class="`ui-banner--${tone}`" :role="role">
    <span class="ui-banner-icon"><UiIcon :name="icon" /></span>
    <div class="ui-banner-body">
      <p class="ui-banner-title t-body">{{ title }}</p>
      <div v-if="$slots.default" class="ui-banner-text t-sm"><slot /></div>
    </div>
  </div>
</template>

<style scoped>
.ui-banner {
  display: flex;
  gap: var(--space-3);
  padding: var(--space-3) var(--space-4);
  border: var(--border-width) solid var(--border);
  border-radius: var(--radius-md);
  color: var(--text);
}

/* The icon is centred on the title's first line (ui-taste "Icons sit on the text's
   line"): its box is one body line high. */
.ui-banner-icon {
  display: flex;
  align-items: center;
  height: calc(var(--font-size-body) * var(--line-height-body));
}

.ui-banner-body {
  display: grid;
  gap: var(--space-1);
}

.ui-banner-title {
  font-weight: var(--font-weight-medium);
}

.ui-banner-text {
  display: grid;
  gap: var(--space-2);
}

.ui-banner-text :deep(ul) {
  display: grid;
  gap: var(--space-1);
  margin: 0;
  padding-left: var(--space-6);
}

.ui-banner--info {
  border-color: var(--info-edge);
  background: var(--info-tint);
}

.ui-banner--info .ui-banner-icon {
  color: var(--info);
}

.ui-banner--warning {
  border-color: var(--warning-edge);
  background: var(--warning-tint);
}

.ui-banner--warning .ui-banner-icon {
  color: var(--warning);
}

.ui-banner--danger {
  border-color: var(--danger-edge);
  background: var(--danger-tint);
}

.ui-banner--danger .ui-banner-icon {
  color: var(--danger);
}
</style>
