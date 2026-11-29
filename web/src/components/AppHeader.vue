<script setup lang="ts">
import ThemeToggle from './ui/ThemeToggle.vue'
</script>

<template>
  <header class="app-header">
    <div class="app-header-inner">
      <RouterLink to="/" class="app-header-brand">Smart Campaign Composer</RouterLink>
      <ThemeToggle />
    </div>
  </header>
</template>

<style scoped>
.app-header {
  border-bottom: var(--border-width) solid var(--border);
}

.app-header-inner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-4);
  max-width: var(--layout-max);
  margin: 0 auto;
  padding: var(--space-4) var(--space-6);
}

.app-header-brand {
  color: var(--text);
  font-size: var(--font-size-sm);
  font-weight: var(--font-weight-semibold);
  text-decoration: none;
}
</style>
