<script setup lang="ts">
// A message as the recipient gets it (FR-CNT-13), in the framed box that marks exactly
// what goes out (the one framed exception in ui-taste). It is rendered with the
// audience's longest name, the link and the legal footer, and what the app adds is
// marked: the name and the link are underlined, the footer is muted. The raw template
// with {{first_name}} never shows here (ui-taste "Primary and secondary information").
//
// Text from the LLM and from the marketer is untrusted, so it is only ever
// interpolated: Vue escapes it, and eslint's vue/no-v-html is an error. Line breaks are
// kept by CSS, not by markup.
//
// `dimmed` is a rejected answer that Claude is rewriting: still shown, but not as copy
// that could be used. `reserve` keeps the box at its usual height while text streams in,
// so nothing below it jumps.
import type { Segment } from '../composables/useLimits'

const {
  body,
  subject,
  dimmed = false,
  reserve = false,
} = defineProps<{
  body: Segment[]
  subject?: Segment[]
  dimmed?: boolean
  reserve?: boolean
}>()
</script>

<template>
  <div
    class="content-preview"
    :class="{ 'content-preview--dimmed': dimmed, 'content-preview--reserve': reserve }"
  >
    <p v-if="subject" class="content-preview-subject t-body">
      <span class="t-label t-muted">Konu</span>
      <span class="content-preview-subject-text">
        <span
          v-for="(s, i) in subject"
          :key="i"
          :class="{ 'content-preview-added': s.kind === 'name' || s.kind === 'link' }"
          >{{ s.text }}</span
        >
      </span>
    </p>
    <p class="content-preview-text t-body">
      <span
        v-for="(s, i) in body"
        :key="i"
        :class="{
          'content-preview-added': s.kind === 'name' || s.kind === 'link',
          'content-preview-footer': s.kind === 'footer',
        }"
        >{{ s.text }}</span
      >
    </p>
  </div>
</template>

<style scoped>
.content-preview {
  display: grid;
  gap: var(--space-2);
  max-width: var(--measure);
  padding: var(--space-3) var(--space-4);
  border: var(--border-width) solid var(--border);
  border-radius: var(--radius-md);
  background: var(--surface);
  transition: color var(--dur-base) var(--ease-in-out);
}

.content-preview--reserve {
  min-height: calc(var(--control-height) * 5);
  align-content: start;
}

.content-preview--dimmed {
  color: var(--text-muted);
}

.content-preview-subject {
  display: grid;
  gap: var(--space-1);
  margin: 0;
  padding-bottom: var(--space-2);
  border-bottom: var(--border-width) solid var(--border);
}

.content-preview-subject-text {
  font-weight: var(--font-weight-medium);
}

.content-preview-text {
  margin: 0;
  min-height: calc(var(--font-size-body) * var(--line-height-body));
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

.content-preview-added {
  text-decoration: underline dotted;
  text-decoration-color: var(--border-strong);
  text-underline-offset: var(--space-1);
}

.content-preview-footer {
  color: var(--text-muted);
}
</style>
