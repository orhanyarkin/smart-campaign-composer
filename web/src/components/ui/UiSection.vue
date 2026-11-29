<script setup lang="ts">
import { useId } from 'vue'

// A titled part of a view, with no frame: space and the heading separate it from the
// next one. It is a <section> named by its heading, so it is a landmark region that
// keyboard and screen-reader users can jump to. `actions` sits at the heading's end.
const { title } = defineProps<{ title: string }>()

const headingId = useId()
</script>

<template>
  <section class="ui-section" :aria-labelledby="headingId">
    <div class="ui-section-head">
      <h2 :id="headingId" class="t-h2">{{ title }}</h2>
      <div v-if="$slots.actions" class="ui-section-actions"><slot name="actions" /></div>
    </div>
    <slot />
  </section>
</template>

<style scoped>
.ui-section {
  display: grid;
  align-content: start;
  gap: var(--space-6);
}

.ui-section-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--space-4);
}

.ui-section-actions {
  display: flex;
  align-items: center;
  gap: var(--space-3);
}
</style>
