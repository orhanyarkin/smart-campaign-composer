<script setup lang="ts">
import { computed } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import UiIcon from './UiIcon.vue'

// The campaign flow as an ordered list: brief, audience, messages, approval, send. It is
// progress, not tabs:
// - a finished step is a link back when the view gives it a `to` (going back resets
//   what came after it, which the view says);
// - the current step carries the accent and aria-current="step", the only accented one;
// - a later step is plain muted text, not focusable, with "henüz açılmadı" for screen
//   readers, so it never looks like a tab that can be opened.
// The names are at body size so they read at a glance (the user's rule after slice 2).
// On a phone the five names do not fit: the bars stay, and one line under them says
// which step of how many and what comes next; the page title right below names the
// step, so the line does not repeat it.
export interface Step {
  name: string
  state: 'done' | 'current' | 'upcoming'
  to?: RouteLocationRaw
}

const { steps } = defineProps<{ steps: readonly Step[] }>()

const caption = computed(() => {
  const index = steps.findIndex((s) => s.state === 'current')
  if (index < 0) {
    return ''
  }
  const next = steps[index + 1]
  const where = `Adım ${index + 1}/${steps.length}`
  return next ? `${where}, sonra ${next.name}` : where
})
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
    <!-- The list already says all of this to screen readers. -->
    <p v-if="caption" class="ui-steps-caption t-num" aria-hidden="true">{{ caption }}</p>
  </nav>
</template>

<style scoped>
.ui-steps {
  display: grid;
  gap: var(--space-2);
}

.ui-steps-list {
  display: grid;
  grid-auto-columns: minmax(0, 1fr);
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
  font-size: var(--font-size-body);
  line-height: var(--line-height-snug);
}

/* Index, name and check share the words' line; the check is centred on it. */
.ui-step-label {
  display: inline-flex;
  align-items: baseline;
  gap: var(--space-2);
  color: inherit;
  text-decoration: none;
}

.ui-step-label > :deep(.ui-icon) {
  align-self: center;
}

a.ui-step-label:hover {
  text-decoration: underline;
}

.ui-step--done {
  color: var(--text);
  border-bottom-color: var(--border-strong);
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
}

.ui-steps-caption {
  display: none;
  margin: 0;
  color: var(--text-muted);
  font-size: var(--font-size-sm);
}

/* On a phone only the bars stay on screen; screen readers still read every name. */
@media (max-width: 40rem) {
  .ui-step {
    padding: 0;
  }

  /* literal-ok: the visually-hidden clip box, as in base.css. */
  .ui-step-label {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  /* A link back stays reachable from the keyboard, and shows itself when focused. */
  a.ui-step-label:focus-visible {
    position: static;
    width: auto;
    height: auto;
    clip-path: none;
  }

  .ui-steps-caption {
    display: block;
  }
}
</style>
