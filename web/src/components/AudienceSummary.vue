<script setup lang="ts">
// The audience in short, in the reference column from the content step on (D-11): the
// rule sentence and the count per channel, from the stored rule, counted anew without
// the LLM. Once approved, the counts are the frozen ones of the selected channels, as of
// the approval, and nothing is counted again (FR-APR-01).
import { computed, shallowRef } from 'vue'
import { showAudience, type Preview } from '../api/campaigns'
import UiSkeleton from './ui/UiSkeleton.vue'

const { campaignId } = defineProps<{ campaignId: string }>()

const preview = shallowRef<Preview | null>(null)
const failed = shallowRef(false)
showAudience(campaignId)
  .then((p) => (preview.value = p))
  .catch(() => (failed.value = true))

const counts = new Intl.NumberFormat('tr-TR')

// The time is the count's own, so the summary says when it was counted (ui-taste).
function time(iso: string, zone: string) {
  return new Intl.DateTimeFormat('tr-TR', { timeStyle: 'short', timeZone: zone }).format(
    new Date(iso),
  )
}

const line = computed(() => {
  const p = preview.value
  if (!p?.counts) {
    return ''
  }
  const at = p.as_of ? `, ${time(p.as_of, p.zone)}` : ''
  if (p.approval) {
    const parts = p.approval.channels.map((ch) =>
      ch === 'sms'
        ? `SMS ${counts.format(p.counts?.sms ?? 0)} kişi`
        : `e-posta ${counts.format(p.counts?.email ?? 0)} kişi`,
    )
    return `Onayda donduruldu: ${parts.join(', ')}${at}.`
  }
  return `İzinli ve iletişim bilgisi kayıtlı: SMS ${counts.format(p.counts.sms)} kişi, e-posta ${counts.format(p.counts.email)} kişi${at ? `${at} itibarıyla` : ''}.`
})
</script>

<template>
  <div class="audience-summary">
    <template v-if="preview?.description && preview.counts">
      <p class="t-sm audience-summary-sentence">{{ preview.description.sentence }}</p>
      <p class="t-sm t-muted t-num">{{ line }}</p>
    </template>
    <p v-else-if="failed" class="t-sm t-muted">Kitle yüklenemedi.</p>
    <UiSkeleton v-else label="Kitle yükleniyor" :lines="2" />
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

/* On a phone the summary is the counts alone, so the work starts on the first screen
   (D-11); the sentence is in the audience step, one "Kitleye dön" away. */
@media (max-width: 40rem) {
  .audience-summary-sentence {
    display: none;
  }
}
</style>
