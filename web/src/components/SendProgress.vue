<script setup lang="ts">
// The send of an approved campaign (SPEC §4.1 step 6, FR-SND-09; the user's decision 4A,
// 2026-12-01). While the campaign sends it asks for its stats every 2 s and shows one line
// of progress; once completed it says how many people got the messages and how many SMS
// went out, each SMS counted on the text that was sent (FR-SND-05), and lists apart each
// way a message could end without going out. The dashboard (slice 7) streams the same
// numbers instead of asking.
//
// Only the status word is announced (aria-live): it changes with the state, while the
// count changes every 2 s, which a screen reader must not read out each time
// (NFR-A11Y-01).
import { computed, onBeforeUnmount, shallowRef } from 'vue'
import { getStats, type ChannelStats, type SendStats } from '../api/campaigns'
import UiFigure from './ui/UiFigure.vue'
import UiSkeleton from './ui/UiSkeleton.vue'
import UiStatus from './ui/UiStatus.vue'

const { campaignId } = defineProps<{ campaignId: string }>()

/** How often the stats are asked for while the campaign sends. */
const POLL_MS = 2000

const number = new Intl.NumberFormat('tr-TR')
const stats = shallowRef<SendStats | null>(null)
const unreachable = shallowRef(false)

let timer: ReturnType<typeof setTimeout> | undefined
let controller: AbortController | undefined
let stopped = false

async function poll() {
  controller = new AbortController()
  try {
    stats.value = await getStats(campaignId, controller.signal)
    unreachable.value = false
  } catch (e) {
    if (stopped || (e instanceof DOMException && e.name === 'AbortError')) {
      return
    }
    unreachable.value = true
  }
  if (!stopped && stats.value?.status !== 'completed') {
    timer = setTimeout(() => void poll(), POLL_MS)
  }
}
void poll()
onBeforeUnmount(() => {
  stopped = true
  clearTimeout(timer)
  controller?.abort()
})

const NAMES: Record<ChannelStats['channel'], string> = { sms: 'SMS', email: 'E-posta' }

const sum = (pick: (c: ChannelStats) => number) =>
  (stats.value?.channels ?? []).reduce((n, c) => n + pick(c), 0)

/** Nothing has been tried yet: the worker has not reached the campaign. */
const waiting = computed(
  () =>
    stats.value !== null &&
    stats.value.status === 'approved' &&
    sum((c) => c.sending + c.retrying + c.accepted + c.failed) === 0,
)

const progress = computed(() => {
  const total = sum((c) => c.frozen)
  const sent = sum((c) => c.accepted)
  const retrying = sum((c) => c.retrying)
  const line = `${number.format(total)} mesajdan ${number.format(sent)} tanesi gönderildi`
  return retrying > 0 ? `${line}; ${number.format(retrying)} tanesi yeniden denenecek.` : `${line}.`
})

/** "240 kişiye 251 SMS ve 284 kişiye e-posta gönderildi." */
const outcome = computed(() => {
  const parts = (stats.value?.channels ?? []).map((c) =>
    c.channel === 'sms'
      ? `${number.format(c.accepted)} kişiye ${number.format(c.sms_sent ?? 0)} SMS`
      : `${number.format(c.accepted)} kişiye e-posta`,
  )
  return `${parts.join(' ve ')} gönderildi.`
})

/** Each way a message ended without going out, per channel, when it happened. */
const notSent = computed(() => {
  const rows: { key: string; label: string; value: number; note: string }[] = []
  for (const c of stats.value?.channels ?? []) {
    const name = NAMES[c.channel]
    const kinds = [
      {
        kind: 'failed',
        value: c.failed,
        label: `${name} gönderilemedi`,
        note: 'Sağlayıcı kabul etmedi ya da denemeler sonuç vermedi.',
      },
      {
        kind: 'failed_validation',
        value: c.failed_validation,
        label: `${name} sınırı aştı`,
        note: 'Alıcının adıyla mesaj karakter sınırını aştı; kesilip gönderilmedi.',
      },
      {
        kind: 'skipped_no_consent',
        value: c.skipped_no_consent,
        label: `${name} izni geri çekildi`,
        note: `Onaydan sonra bu kanaldan mesaj almak istemediğini bildirdi.`,
      },
    ]
    for (const k of kinds) {
      if (k.value > 0) {
        rows.push({ key: `${c.channel}-${k.kind}`, label: k.label, value: k.value, note: k.note })
      }
    }
  }
  return rows
})
</script>

<template>
  <div class="send-progress">
    <UiSkeleton
      v-if="stats === null && !unreachable"
      label="Gönderim durumu yükleniyor"
      :lines="1"
    />

    <p v-else-if="stats === null" class="t-body t-muted">
      Gönderim durumu şu an alınamıyor; yeniden deneniyor.
    </p>

    <template v-else>
      <p v-if="waiting" class="t-body send-progress-line">
        Mesajlar gönderim için sırada; henüz hiçbir şey gönderilmedi.
      </p>

      <div v-else class="send-progress-state">
        <span aria-live="polite">
          <UiStatus v-if="stats.status === 'completed'" tone="success">Tamamlandı</UiStatus>
          <UiStatus v-else tone="info">Gönderiliyor</UiStatus>
        </span>
        <p class="t-body t-num send-progress-line">
          {{ stats.status === 'completed' ? outcome : progress }}
        </p>
      </div>

      <template v-if="stats.status === 'completed'">
        <dl v-if="notSent.length > 0" class="send-progress-rows">
          <UiFigure
            v-for="r in notSent"
            :key="r.key"
            :label="r.label"
            :value="number.format(r.value)"
            unit="kişi"
            >{{ r.note }}</UiFigure
          >
        </dl>
        <p class="t-sm t-muted send-progress-line">
          Gönderildi, sağlayıcının mesajı kabul ettiği anlamına gelir; alıcıya ulaşıp ulaşmadığı
          ayrıca bildirilmiyor.
        </p>
      </template>

      <p v-if="unreachable" class="t-sm t-muted">
        Gönderim durumu şu an alınamıyor; yeniden deneniyor.
      </p>
    </template>
  </div>
</template>

<style scoped>
.send-progress {
  display: grid;
  gap: var(--space-3);
}

.send-progress-state {
  display: grid;
  gap: var(--space-2);
}

.send-progress-line {
  max-width: var(--measure);
}

.send-progress-rows {
  margin: 0;
  max-width: var(--measure);
}
</style>
