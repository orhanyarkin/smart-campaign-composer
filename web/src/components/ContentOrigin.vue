<script setup lang="ts">
// Once per section, plainly: the messages are written by AI, and edited by the
// marketer when they were (ui-taste "Writing for the marketer"). It sits beside the
// heading of the messages, the page title on the messages step and the section title on
// the approval and sending steps, so it reads as about the messages and not about the
// control under it (the user's decision, 2026-11-30). No model or assistant name.
const { edited = false } = defineProps<{ edited?: boolean }>()
</script>

<template>
  <p class="t-label t-muted content-origin">
    {{ edited ? 'Yapay zekâ ile hazırlandı, elle düzenlendi' : 'Yapay zekâ ile hazırlandı' }}
  </p>
</template>

<style scoped>
.content-origin {
  margin: 0;
}
</style>
