<script setup lang="ts">
import { useId } from 'vue'
// A titled part of a view, with no frame: space and the heading separate it from the
// next one. It is a <section> named by its heading, so it is a landmark region that
// keyboard and screen-reader users can jump to. `meta` sits right after the title, on
// its line, for a short note about what the section holds ("Yapay zekâ ile
// hazırlandı"); `actions` sits at the heading's end. Neither adds height: a link-style
// button or a small label, so sections with and without them start their content on the
// same line. `quiet` is for the reference column (ui-taste "Two weights of column"): a
// small muted label instead of a heading-sized title.
const { title, quiet = false } = defineProps<{ title: string; quiet?: boolean }>()
const headingId = useId()
</script>

<template>
  <section class="ui-section" :class="{ 'ui-section--quiet': quiet }" :aria-labelledby="headingId">
    <div class="ui-section-head">
      <div class="ui-section-title">
        <h2 :id="headingId" :class="quiet ? 't-label t-muted' : 't-h2'">{{ title }}</h2>
        <slot name="meta" />
      </div>
      <div v-if="$slots.actions" class="ui-section-actions t-sm"><slot name="actions" /></div>
    </div>
    <slot />
  </section>
</template>

<style scoped>
.ui-section {
  display: grid;
  align-content: start;
  gap: var(--space-3);
}

.ui-section--quiet {
  gap: var(--space-2);
}

.ui-section-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--space-4);
}

.ui-section-title {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--space-1) var(--space-3);
}

.ui-section-actions {
  display: flex;
  align-items: baseline;
  gap: var(--space-3);
}
</style>
