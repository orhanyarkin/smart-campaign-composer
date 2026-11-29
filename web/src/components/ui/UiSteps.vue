<script setup lang="ts">
import type { RouteLocationRaw } from 'vue-router'
import UiIcon from './UiIcon.vue'

// The campaign flow as an ordered list: brief, audience, content, approval, send. It is
// progress, not tabs:
// - a finished step is a link back when the view gives it a `to` (going back resets
//   what came after it, which the view says);
// - the current step carries the accent and aria-current="step";
// - a later step is plain muted text, not focusable, with "henüz açılmadı" for screen
//   readers, so it never looks like a tab that can be opened.
export interface Step {
  name: string
  state: 'done' | 'current' | 'upcoming'
  to?: RouteLocationRaw
}

const { steps } = defineProps<{ steps: readonly Step[] }>()
</script>

<template>
  <nav class="ui-steps" aria-label="Kampanya adımları">
    <ol class="ui-steps-list">
      <li
        v-for="(step, index) in steps"
        :key="step.name"
        class="ui-step"
        :class="`ui-step--${step.state}`"
        :aria-current="step.state === 'current' ? 'step' : undefined"
      >
        <RouterLink v-if="step.state === 'done' && step.to" :to="step.to" class="ui-step-label">
          <span class="ui-step-index t-num">{{ index + 1 }}</span>
          <span class="ui-step-name">{{ ' ' + step.name }}</span>
          <UiIcon name="check" />
        </RouterLink>
        <span v-else class="ui-step-label">
          <span class="ui-step-index t-num">{{ index + 1 }}</span>
          <span class="ui-step-name">{{ ' ' + step.name }}</span>
          <UiIcon v-if="step.state === 'done'" name="check" />
          <span v-if="step.state === 'upcoming'" class="visually-hidden">, henüz açılmadı</span>
        </span>
      </li>
    </ol>
  </nav>
</template>

<style scoped>
.ui-steps {
  overflow-x: auto;
}

.ui-steps-list {
  display: grid;
  grid-auto-columns: minmax(max-content, 1fr);
  grid-auto-flow: column;
  gap: var(--space-2);
  margin: 0;
  padding: 0;
  list-style: none;
}

.ui-step {
  padding: var(--space-2) 0 var(--space-3);
  border-bottom: var(--ring-width) solid var(--border);
  color: var(--text-muted);
  font-size: var(--font-size-sm);
}

.ui-step-label {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2);
  color: inherit;
  text-decoration: none;
}

a.ui-step-label:hover {
  text-decoration: underline;
}

.ui-step-index {
  color: inherit;
}

.ui-step--done {
  color: var(--text);
  border-bottom-color: var(--text);
}

.ui-step--done :deep(.ui-icon) {
  color: var(--success);
}

.ui-step--current {
  color: var(--primary);
  font-weight: var(--font-weight-semibold);
  border-bottom-color: var(--primary);
}

.ui-step--upcoming {
  border-bottom-style: dashed;
  border-bottom-color: var(--border-strong);
}

/* On a phone the five names do not fit: only the current step keeps its name on screen,
   the others show their number and mark. Screen readers still read every name. */
@media (max-width: 40rem) {
  /* literal-ok: the visually-hidden clip box, as in base.css. */
  .ui-step:not(.ui-step--current) .ui-step-name {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
}
</style>
