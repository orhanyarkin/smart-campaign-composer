<script setup lang="ts">
// The send of an approved campaign (SPEC §4.1 step 6, FR-SND-09; the user's decision 4A,
// 2026-12-01). While the campaign sends it asks for its stats every 2 s and shows one line
// of progress; once completed it says how many people got the messages and how many SMS
// went out, each SMS counted on the text that was sent (FR-SND-05), and lists apart, and
// quieter, each way a message did not go out. The dashboard (slice 7) streams the same
// numbers instead of asking.
//
// Every state has the same shape (the ux-reviewer's U3, 08-send): a status word, a time,
// a sentence. The time moves only when the send does, so a send that stalls shows it:
// how long it has waited since approval, how long since a message last went out, or when
// it completed. Only the status word is announced (aria-live): the counts change every
// 2 s, which a screen reader must not read out each time (NFR-A11Y-01).
import { computed, onBeforeUnmount, shallowRef } from 'vue'
import { getStats, type ChannelStats, type SendStats } from '../api/campaigns'
import { formatElapsed } from '../composables/useElapsed'
import UiFigure from './ui/UiFigure.vue'
import UiSkeleton from './ui/UiSkeleton.vue'
import UiStatus from './ui/UiStatus.vue'

const { campaignId } = defineProps<{ campaignId: string }>()
const emit = defineEmits<{
  /** The send's state, each time it changes. */
  status: [status: SendStats['status']]
}>()

/** How often the stats are asked for while the campaign sends. */
const POLL_MS = 2000

const number = new Intl.NumberFormat('tr-TR')
const stats = shallowRef<SendStats | null>(null)
const unreachable = shallowRef(false)
// When the stats last came, for "son bilgi ... önce" while they cannot be fetched.
const fetchedAt = shallowRef(0)

// The clock the waits are counted with, once a second while the send is not done.
const now = shallowRef(Date.now())
const tick = setInterval(() => {
  now.value = Date.now()
}, 1000)

let timer: ReturnType<typeof setTimeout> | undefined
let controller: AbortController | undefined
let stopped = false

async function poll() {
  controller = new AbortController()
  try {
    const next = await getStats(campaignId, controller.signal)
    if (next.status !== stats.value?.status) {
      emit('status', next.status)
    }
    stats.value = next
    fetchedAt.value = Date.now()
    unreachable.value = false
  } catch (e) {
    if (stopped || (e instanceof DOMException && e.name === 'AbortError')) {
      return
    }
    unreachable.value = true
  }
  if (stats.value?.status === 'completed') {
    // Done: nothing is asked for again, and no wait is counted.
    clearInterval(tick)
  } else if (!stopped) {
    timer = setTimeout(() => void poll(), POLL_MS)
  }
}
void poll()

onBeforeUnmount(() => {
  stopped = true
  clearTimeout(timer)
  clearInterval(tick)
  controller?.abort()
})

/** How long ago a moment was, in words: "12 sn", "3 dk 5 sn". */
function since(at: string | number): string {
  const t = typeof at === 'number' ? at : Date.parse(at)
  return formatElapsed(Math.max(0, Math.floor((now.value - t) / 1000)))
}

const NAMES: Record<ChannelStats['channel'], string> = { sms: 'SMS', email: 'e-posta' }

const channels = computed(() => stats.value?.channels ?? [])
const sum = (pick: (c: ChannelStats) => number) => channels.value.reduce((n, c) => n + pick(c), 0)

type State = 'queued' | 'sending' | 'completed'
const state = computed<State>(() => {
  const s = stats.value
  if (s?.status === 'completed') {
    return 'completed'
  }
  // Nothing tried yet: the worker has not reached the campaign.
  return s?.status === 'approved' &&
    sum((c) => c.sending + c.retrying + c.accepted + c.failed) === 0
    ? 'queued'
    : 'sending'
})

/** The time beside the status word, which moves only when the send does. */
const time = computed(() => {
  const s = stats.value
  if (!s) {
    return ''
  }
  if (unreachable.value) {
    return `son bilgi ${since(fetchedAt.value)} önce`
  }
  if (state.value === 'completed') {
    return s.completed_at
      ? new Intl.DateTimeFormat('tr-TR', {
          dateStyle: 'long',
          timeStyle: 'short',
          timeZone: s.zone || undefined,
        }).format(new Date(s.completed_at))
      : ''
  }
  if (state.value === 'sending' && s.last_sent_at) {
    return `son gönderim ${since(s.last_sent_at)} önce`
  }
  return `onaydan bu yana ${since(s.approved_at)}`
})

/** One line, per channel, in people (the unit every count on the step has). */
const progress = computed(() => {
  const parts = channels.value.map((c, i) => {
    const name = c.channel === 'sms' ? 'SMS' : i === 0 ? 'E-posta' : 'e-posta'
    return `${name} ${number.format(c.frozen)} kişiden ${number.format(c.accepted)} kişiye`
  })
  return `${parts.join(', ')} gönderildi.`
})

const retrying = computed(() => sum((c) => c.retrying))

/** "240 kişiye 251 SMS ve 283 kişiye e-posta gönderildi." */
const outcome = computed(() => {
  const parts = channels.value.map((c) =>
    c.channel === 'sms'
      ? `${number.format(c.accepted)} kişiye ${number.format(c.sms_sent ?? 0)} SMS`
      : `${number.format(c.accepted)} kişiye e-posta`,
  )
  return `${parts.join(' ve ')} gönderildi.`
})

/** Some recipients' names made the SMS more than one message (FR-CNT-10). */
const moreSMS = computed(() =>
  channels.value.some((c) => c.channel === 'sms' && (c.sms_sent ?? 0) > c.accepted),
)

const notSentOf = (c: ChannelStats) => c.failed + c.failed_validation + c.skipped_no_consent

/** "SMS 6 kişiye, e-posta 3 kişiye gönderilmedi; ..." */
const notSentSentence = computed(() => {
  const parts = channels.value
    .filter((c) => notSentOf(c) > 0)
    .map((c, i) => {
      const name = NAMES[c.channel]
      return `${i === 0 ? name.charAt(0).toLocaleUpperCase('tr') + name.slice(1) : name} ${number.format(notSentOf(c))} kişiye`
    })
  return parts.length > 0
    ? `${parts.join(', ')} gönderilmedi; bu kişilere yeniden gönderilmez.`
    : ''
})

/** Each way a message ended without going out, per channel, when it happened. */
const notSent = computed(() => {
  const rows: { key: string; label: string; value: number; note: string }[] = []
  for (const c of channels.value) {
    const name = c.channel === 'sms' ? 'SMS' : 'E-posta'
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
        note: 'Onaydan sonra adı değişen alıcıda mesaj karakter sınırını aştı; kısaltılmadı ve gönderilmedi.',
      },
      {
        kind: 'skipped_no_consent',
        value: c.skipped_no_consent,
        label: `${name} izni geri çekildi`,
        note: 'Onaydan sonra bu kanaldan mesaj almak istemediğini bildirdi; gönderilmedi.',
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

const accepted =
  '“Gönderildi”, sağlayıcının mesajı kabul ettiği anlamına gelir; alıcıya ulaşıp ulaşmadığı ayrıca bildirilmiyor.'

// The muted line under a sentence that says "gönderildi": what the word means, then
// what qualifies the numbers above it (the ux-reviewer's U6).
const sendingNote = computed(() =>
  retrying.value > 0
    ? `${accepted} ${number.format(retrying.value)} mesaj yeniden denenecek.`
    : accepted,
)
const completedNote = computed(() =>
  moreSMS.value
    ? `${accepted} Bazı alıcıların adıyla mesaj birden fazla SMS olarak gitti.`
    : accepted,
)
</script>

<template>
  <div class="send-progress">
    <!-- Loading keeps the shape of what comes: a status line and a sentence. -->
    <div v-if="stats === null && !unreachable" class="send-progress-state">
      <UiSkeleton label="Gönderim durumu yükleniyor" :lines="2" />
    </div>

    <div v-else-if="stats === null" class="send-progress-state">
      <p class="send-progress-status">
        <span aria-live="polite"><UiStatus tone="info">Durum alınamıyor</UiStatus></span>
      </p>
      <p class="t-body send-progress-line">
        Gönderim bundan etkilenmez; durum gelince burada görünür.
      </p>
    </div>

    <template v-else>
      <div class="send-progress-state">
        <p class="send-progress-status">
          <span aria-live="polite">
            <UiStatus v-if="unreachable" tone="info">Durum alınamıyor</UiStatus>
            <UiStatus v-else-if="state === 'completed'" tone="success">Tamamlandı</UiStatus>
            <UiStatus v-else-if="state === 'sending'" tone="info">Gönderiliyor</UiStatus>
            <UiStatus v-else tone="info">Sırada</UiStatus>
          </span>
          <span v-if="time" class="t-sm t-muted t-num">{{ time }}</span>
        </p>

        <template v-if="state === 'queued'">
          <p class="t-body send-progress-line">
            Mesajlar gönderim için sırada; henüz hiçbir şey gönderilmedi.
          </p>
        </template>
        <template v-else-if="state === 'sending'">
          <p class="t-body t-num send-progress-line">{{ progress }}</p>
          <p class="t-sm t-muted send-progress-line">{{ sendingNote }}</p>
        </template>
        <template v-else>
          <p class="t-lead t-num send-progress-line">{{ outcome }}</p>
          <p class="t-sm t-muted send-progress-line">{{ completedNote }}</p>
        </template>

        <p v-if="unreachable" class="t-sm t-muted send-progress-line">
          Gönderim bundan etkilenmez; durum gelince burada görünür.
        </p>
      </div>

      <div v-if="state === 'completed' && notSent.length > 0" class="send-progress-rest">
        <p class="t-body send-progress-line">{{ notSentSentence }}</p>
        <dl class="send-progress-rows">
          <UiFigure
            v-for="r in notSent"
            :key="r.key"
            :label="r.label"
            :value="number.format(r.value)"
            unit="kişi"
            quiet
            >{{ r.note }}</UiFigure
          >
        </dl>
      </div>

      <p v-if="state === 'completed'" class="t-body">
        <RouterLink to="/">Yeni bir kampanya başlatın.</RouterLink>
      </p>
    </template>
  </div>
</template>

<style scoped>
/* The state, what did not go out, and the next action are groups of one part
   (ui-taste spacing table). */
.send-progress {
  display: grid;
  gap: var(--space-8);
}

.send-progress-state {
  display: grid;
  gap: var(--space-2);
}

.send-progress-status {
  align-items: baseline;
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1) var(--space-3);
  margin: 0;
}

.send-progress-line {
  max-width: var(--measure);
}

.send-progress-rest {
  display: grid;
  gap: var(--space-3);
  max-width: var(--measure);
}

.send-progress-rows {
  margin: 0;
}
</style>
