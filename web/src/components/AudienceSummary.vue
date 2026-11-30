<script setup lang="ts">
// The audience in short, in the reference column from the content step on (D-11): the
// rule sentence and the count per channel, from the stored rule, counted anew without
// the LLM. From the approval step on it is the sentence alone: the work column holds
// the counts there, frozen once approved (FR-APR-01).
import { computed, shallowRef } from 'vue'
import { showAudience, type Preview } from '../api/campaigns'
import UiSkeleton from './ui/UiSkeleton.vue'

const { campaignId, withCounts = true } = defineProps<{
  campaignId: string
  /** Off on the approval step, where the work column carries the counts. */
  withCounts?: boolean
}>()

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
  const at = p.as_of ? `, ${time(p.as_of, p.zone)} itibarıyla` : ''
  return `İzinli ve iletişim bilgisi kayıtlı: SMS ${counts.format(p.counts.sms)} kişi, e-posta ${counts.format(p.counts.email)} kişi${at}.`
})
</script>

<template>
  <div class="audience-summary">
    <template v-if="preview?.description && preview.counts">
      <!-- Without the counts, the sentence stays on a phone too. -->
      <p
        class="t-sm audience-summary-sentence"
        :class="{ 'audience-summary-sentence--always': !withCounts }"
      >
        {{ preview.description.sentence }}
      </p>
      <p v-if="withCounts" class="t-sm t-muted t-num">{{ line }}</p>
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
  .audience-summary-sentence:not(.audience-summary-sentence--always) {
    display: none;
  }
}
</style>
