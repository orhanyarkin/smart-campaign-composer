<script setup lang="ts">
// The audience in short, in the reference column of the content step (D-11): the rule
// sentence and the count per channel, from the stored rule, counted anew without the
// LLM. The audience step itself is one click away.
import { shallowRef } from 'vue'
import { showAudience, type Preview } from '../api/campaigns'

const { campaignId } = defineProps<{ campaignId: string }>()

const preview = shallowRef<Preview | null>(null)
const failed = shallowRef(false)
showAudience(campaignId)
  .then((p) => (preview.value = p))
  .catch(() => (failed.value = true))

const counts = new Intl.NumberFormat('tr-TR')
</script>

<template>
  <div class="audience-summary">
    <template v-if="preview?.description && preview.counts">
      <p class="t-body">{{ preview.description.sentence }}</p>
      <p class="t-sm t-muted t-num">
        SMS {{ counts.format(preview.counts.sms) }} kişi, e-posta
        {{ counts.format(preview.counts.email) }} kişi
      </p>
    </template>
    <p v-else-if="failed" class="t-sm t-muted">Kitle yüklenemedi.</p>
    <p v-else class="t-sm t-muted">Kitle yükleniyor…</p>
  </div>
</template>

<style scoped>
.audience-summary {
  display: grid;
  gap: var(--space-2);
}

.audience-summary p {
  margin: 0;
}
</style>
