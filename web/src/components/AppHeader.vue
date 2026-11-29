<script setup lang="ts">
import ThemeToggle from './ui/ThemeToggle.vue'
</script>

<template>
  <header class="app-header">
    <div class="app-header-inner">
      <RouterLink to="/" class="app-header-brand">Smart Campaign Composer</RouterLink>
      <nav class="app-header-nav" aria-label="Uygulama">
        <RouterLink to="/durum" class="app-header-link t-sm">Sistem durumu</RouterLink>
        <ThemeToggle />
      </nav>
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

.app-header-nav {
  display: flex;
  align-items: center;
  gap: var(--space-4);
}

.app-header-link {
  white-space: nowrap;
  color: var(--text-muted);
}

.app-header-brand {
  color: var(--text);
  font-size: var(--font-size-sm);
  font-weight: var(--font-weight-semibold);
  text-decoration: none;
}
</style>
