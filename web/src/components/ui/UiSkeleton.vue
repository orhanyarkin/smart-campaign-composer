<script setup lang="ts">
// A placeholder in the shape of what is loading (ui-taste "Waiting"): text lines, or the
// framed box of a message, so the page keeps its final layout and nothing jumps when the
// content arrives. It breathes with a quiet opacity pulse, the one repeating motion of
// the app: no shimmer, no gradient, no glow. Under reduced motion it stands still.
//
// The blocks are hidden from screen readers; `label` says once, politely, what is
// loading. When several skeletons fill one place, only the first needs a label.
// The line widths are fixed, not random, so a screenshot is the same every time.
const {
  label = '',
  lines = 3,
  box = false,
} = defineProps<{
  label?: string
  /** Text lines, each a little shorter than the one before. */
  lines?: number
  /** The framed box of a message, instead of lines. */
  box?: boolean
}>()
</script>

<template>
  <div class="ui-skeleton" :role="label ? 'status' : undefined">
    <span v-if="label" class="visually-hidden">{{ label }}</span>
    <div v-if="box" class="ui-skeleton-box ui-skeleton-pulse" aria-hidden="true" />
    <div v-else class="ui-skeleton-lines" aria-hidden="true">
      <span
        v-for="i in lines"
        :key="i"
        class="ui-skeleton-line ui-skeleton-pulse"
        :class="`ui-skeleton-line--${(i - 1) % 6}`"
      />
    </div>
  </div>
</template>

<style scoped>
.ui-skeleton {
  max-width: var(--measure);
}

.ui-skeleton-lines {
  display: grid;
  gap: var(--space-2);
}

.ui-skeleton-line {
  display: block;
  height: var(--font-size-body);
  border-radius: var(--radius-sm);
  background: var(--surface-2);
}

.ui-skeleton-line--0 {
  width: 100%;
}

.ui-skeleton-line--1 {
  width: 92%;
}

.ui-skeleton-line--2 {
  width: 78%;
}

.ui-skeleton-line--3 {
  width: 64%;
}

.ui-skeleton-line--4 {
  width: 86%;
}

.ui-skeleton-line--5 {
  width: 52%;
}

/* The message box's frame and height, as ContentPreview draws it while text streams. */
.ui-skeleton-box {
  min-height: calc(var(--control-height) * 3);
  border: var(--border-width) solid var(--border);
  border-radius: var(--radius-md);
  background: var(--surface-2);
}

.ui-skeleton-pulse {
  animation: ui-skeleton-pulse var(--dur-pulse) var(--ease-in-out) infinite alternate;
}

@keyframes ui-skeleton-pulse {
  from {
    opacity: 1;
  }

  to {
    opacity: 0.45;
  }
}

@media (prefers-reduced-motion: reduce) {
  .ui-skeleton-pulse {
    animation: none;
  }
}
</style>
