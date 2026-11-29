<script setup lang="ts">
import { computed } from 'vue'
import { icons, type IconName } from './icons'

// Decorative by default: the text next to the icon carries the meaning, so the icon is
// hidden from screen readers. Status is never shown by the icon alone (ui-taste skill).
const { name } = defineProps<{ name: IconName }>()

const shape = computed(() => icons[name])
</script>

<template>
  <svg
    class="ui-icon"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="2"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
    focusable="false"
  >
    <circle v-for="(c, i) in shape.circles" :key="`c${i}`" :cx="c.cx" :cy="c.cy" :r="c.r" />
    <path v-for="(d, i) in shape.paths" :key="`p${i}`" :d="d" />
  </svg>
</template>

<style scoped>
.ui-icon {
  width: var(--icon-size);
  height: var(--icon-size);
  flex: none;
}
</style>
