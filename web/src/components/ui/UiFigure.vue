<script setup lang="ts">
// One count with its name, such as the audience per channel: a row of a <dl>, the name
// on the left and the number on the right, tabular so rows line up. The number is
// moderate on purpose: the rule sentence above it is what the marketer must read. The
// caller formats the number (tr-TR). The default slot is a muted note under the name.
//
// `quiet` is for rows that qualify a result above them, such as the people a message did
// not reach: the label at regular weight and the number at body size, so they inform
// without outweighing the result.
const {
  label,
  value,
  unit,
  quiet = false,
} = defineProps<{ label: string; value: string; unit?: string; quiet?: boolean }>()
</script>

<template>
  <div class="ui-figure" :class="{ 'ui-figure--quiet': quiet }">
    <dt class="ui-figure-name">
      <span class="ui-figure-label">{{ label }}</span>
      <span v-if="$slots.default" class="t-sm t-muted"><slot /></span>
    </dt>
    <dd class="ui-figure-value">
      <span class="ui-figure-number t-num">{{ value }}</span>
      <span v-if="unit" class="t-sm t-muted">{{ unit }}</span>
    </dd>
  </div>
</template>

<style scoped>
.ui-figure {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--space-6);
  padding: var(--space-3) 0;
  border-top: var(--border-width) solid var(--border);
}

.ui-figure:last-child {
  border-bottom: var(--border-width) solid var(--border);
}

.ui-figure-name {
  display: grid;
  gap: var(--space-1);
}

.ui-figure-label {
  font-weight: var(--font-weight-medium);
}

.ui-figure-value {
  display: flex;
  align-items: baseline;
  gap: var(--space-2);
  margin: 0;
}

.ui-figure-number {
  font-size: var(--font-size-figure);
  font-weight: var(--font-weight-semibold);
  line-height: var(--line-height-tight);
}

.ui-figure--quiet .ui-figure-label {
  font-weight: var(--font-weight-regular);
}

.ui-figure--quiet .ui-figure-number {
  font-size: var(--font-size-body);
  font-weight: var(--font-weight-regular);
}
</style>
