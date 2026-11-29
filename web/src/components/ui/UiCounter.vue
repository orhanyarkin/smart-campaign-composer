<script setup lang="ts">
import { computed } from 'vue'
import UiStatus from './UiStatus.vue'

// A length against its limit, "118 / 160", in tabular figures. Over the limit it says by
// how much, in words and in the danger colour, never by colour alone (ui-taste skill).
const { value, limit } = defineProps<{ value: number; limit: number }>()

const over = computed(() => value - limit)
const format = new Intl.NumberFormat('tr-TR')
</script>

<template>
  <span class="ui-counter t-sm t-num">
    <span :class="{ 't-muted': over <= 0 }"
      >{{ format.format(value) }} / {{ format.format(limit) }}</span
    >
    <UiStatus v-if="over > 0" tone="danger">{{ format.format(over) }} fazla</UiStatus>
  </span>
</template>

<style scoped>
.ui-counter {
  align-items: baseline;
  display: inline-flex;
  gap: var(--space-2);
}
</style>
