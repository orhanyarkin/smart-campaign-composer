<script setup lang="ts">
import { computed } from 'vue'
import { useTheme } from '../../composables/useTheme'
import UiIcon from './UiIcon.vue'

// A toggle button (FR-UI-02): its name stays "Koyu tema" and aria-pressed says whether
// the dark theme is on, so screen readers announce "Koyu tema, pressed". A native
// button, so Enter and Space work with no extra code.
const { theme, toggle } = useTheme()
const dark = computed(() => theme.value === 'dark')
</script>

<template>
  <button type="button" class="theme-toggle" :aria-pressed="dark" @click="toggle">
    <UiIcon :name="dark ? 'moon' : 'sun'" />
    <span class="visually-hidden">Koyu tema</span>
  </button>
</template>

<style scoped>
.theme-toggle {
  display: inline-grid;
  place-items: center;
  width: var(--control-height);
  height: var(--control-height);
  padding: 0;
  border: var(--border-width) solid var(--border);
  border-radius: var(--radius-md);
  background: var(--surface);
  color: var(--text-muted);
  cursor: pointer;
  transition:
    color var(--dur-fast) var(--ease-out),
    background-color var(--dur-fast) var(--ease-out);
}

.theme-toggle:hover {
  color: var(--text);
  background: var(--surface-2);
}
</style>
