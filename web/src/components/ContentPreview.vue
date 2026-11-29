<script setup lang="ts">
// A message as the recipient gets it, in plain text (FR-CNT-13). Text from the LLM and
// from the marketer is untrusted, so it is only ever interpolated: Vue escapes it, and
// eslint's vue/no-v-html is an error. Line breaks are kept by CSS, not by markup.
const { label, text } = defineProps<{ label: string; text: string }>()
</script>

<template>
  <figure class="content-preview">
    <figcaption class="t-label t-muted">{{ label }}</figcaption>
    <p class="content-preview-text t-body">{{ text }}</p>
  </figure>
</template>

<style scoped>
.content-preview {
  display: grid;
  gap: var(--space-2);
  margin: 0;
}

.content-preview-text {
  margin: 0;
  max-width: var(--measure);
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
</style>
