<script setup lang="ts">
import UiIcon from './UiIcon.vue'
import type { IconName } from './icons'

// One button for the whole app. primary is the one action a panel leads to; secondary
// the others; ghost for quiet actions such as "İptal" next to a primary; link for an
// action inside a line of text or next to a reference label ("Düzenle"), which looks
// like a link and adds no height to its line. Native button attributes (disabled,
// aria-*) fall through to the <button>.
const {
  variant = 'secondary',
  type = 'button',
  icon,
} = defineProps<{
  variant?: 'primary' | 'secondary' | 'ghost' | 'link'
  type?: 'button' | 'submit'
  icon?: IconName
}>()
</script>

<template>
  <button :type="type" class="ui-button" :class="`ui-button--${variant}`">
    <UiIcon v-if="icon" :name="icon" />
    <span><slot /></span>
  </button>
</template>

<style scoped>
.ui-button {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2);
  min-height: var(--control-height);
  padding: 0 var(--space-4);
  border: var(--border-width) solid transparent;
  border-radius: var(--radius-md);
  font-size: var(--font-size-sm);
  font-weight: var(--font-weight-medium);
  line-height: var(--line-height-tight);
  cursor: pointer;
  transition:
    background-color var(--dur-fast) var(--ease-out),
    border-color var(--dur-fast) var(--ease-out),
    color var(--dur-fast) var(--ease-out);
}

.ui-button:disabled {
  cursor: not-allowed;
  background: var(--surface-2);
  border-color: var(--border);
  color: var(--text-muted);
}

.ui-button--primary:not(:disabled) {
  background: var(--primary);
  color: var(--primary-fg);
}

.ui-button--primary:not(:disabled):hover {
  background: var(--primary-hover);
}

.ui-button--secondary:not(:disabled) {
  background: var(--surface);
  border-color: var(--border-strong);
  color: var(--text);
}

.ui-button--secondary:not(:disabled):hover {
  background: var(--surface-2);
}

.ui-button--ghost:not(:disabled) {
  background: transparent;
  color: var(--text);
}

.ui-button--ghost:not(:disabled):hover {
  background: var(--surface-2);
}

.ui-button--link {
  min-height: 0;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--primary);
  line-height: inherit;
  text-decoration: underline;
  text-underline-offset: var(--space-1);
}

.ui-button--link:not(:disabled):hover {
  color: var(--primary-hover);
}
</style>
