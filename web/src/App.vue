<script setup lang="ts">
import AppHeader from './components/AppHeader.vue'
</script>

<template>
  <AppHeader />
  <main class="app-main">
    <RouterView />
  </main>
</template>

<style scoped>
.app-main {
  max-width: var(--layout-max);
  margin: 0 auto;
  padding: var(--space-12) var(--space-6) var(--space-16);
}
</style>
