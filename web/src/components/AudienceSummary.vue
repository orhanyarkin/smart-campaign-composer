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

// The time is the count's own, so the summary says when it was counted (ui-taste).
function time(iso: string, zone: string) {
  return new Intl.DateTimeFormat('tr-TR', { timeStyle: 'short', timeZone: zone }).format(
    new Date(iso),
  )
}
</script>

<template>
  <div class="audience-summary">
    <template v-if="preview?.description && preview.counts">
      <p class="t-sm audience-summary-sentence">{{ preview.description.sentence }}</p>
      <p class="t-sm t-muted t-num">
        İzinli ve iletişim bilgisi kayıtlı: SMS {{ counts.format(preview.counts.sms) }} kişi,
        e-posta {{ counts.format(preview.counts.email) }} kişi<template v-if="preview.as_of"
          >, {{ time(preview.as_of, preview.zone) }} itibarıyla</template
        >.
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

/* On a phone the summary stays short, so the work starts on the first screen (D-11);
   the whole sentence is in the audience step, one "Düzenle" away. */
@media (max-width: 40rem) {
  .audience-summary-sentence {
    display: -webkit-box;
    overflow: hidden;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
  }
}
</style>
