<script setup lang="ts">
// The send of an approved campaign (SPEC §4.1 step 6, FR-SND-09; the user's decision 4A,
// 2026-12-01). While the campaign sends it asks for its stats every 2 s and shows one line
// of progress; once completed it says, per channel in one line, how many people were
// approved, how many got the message (and how many SMS went out, each counted on the text
// that was sent, FR-SND-05), and how many did not (the user's decision on the
// ux-reviewer's U2); then, quieter, each way a message did not go out. The dashboard
// (slice 7) streams the same numbers instead of asking.
//
// Every state has the same shape (the ux-reviewer's U3): a status word, a time, a
// sentence. The time moves only when the send does, so a send that stalls shows it: how
// long it has waited since approval, how long since a message last went out, or when it
// completed. Only the status word is announced (aria-live): the counts change every 2 s,
// which a screen reader must not read out each time (NFR-A11Y-01).
import { computed, onBeforeUnmount, shallowRef } from 'vue'
import {
  getStats,
  type Channel,
  type ChannelCounts,
  type ChannelStats,
  type SendStats,
} from '../api/campaigns'
import { formatElapsed } from '../composables/useElapsed'
import UiFigure from './ui/UiFigure.vue'
import UiSkeleton from './ui/UiSkeleton.vue'
import UiStatus from './ui/UiStatus.vue'

const {
  campaignId,
  frozen,
  channels: approved,
} = defineProps<{
  campaignId: string
  /** The approval's frozen counts and channels: the send's totals before any stats came. */
  frozen: ChannelCounts
  channels: readonly Channel[]
}>()
const emit = defineEmits<{
  /** The send's state, each time it changes. */
  status: [status: SendStats['status']]
}>()

/** How often the stats are asked for while the campaign sends. */
const POLL_MS = 2000

const number = new Intl.NumberFormat('tr-TR')
const stats = shallowRef<SendStats | null>(null)
const unreachable = shallowRef(false)
// When the stats last came, and since when they cannot be fetched.
const fetchedAt = shallowRef(0)
const failingSince = shallowRef(0)

// The clock the waits are counted with, once a second while the send is not done.
const now = shallowRef(Date.now())
const tick = setInterval(() => {
  now.value = Date.now()
}, 1000)

let skew = 0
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
    // The server's clock against the browser's: the send's times are the server's.
    skew = Date.parse(next.now) - fetchedAt.value
    unreachable.value = false
  } catch (e) {
    if (stopped || (e instanceof DOMException && e.name === 'AbortError')) {
      return
    }
    if (!unreachable.value) {
      failingSince.value = Date.now()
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

/**
 * Whole seconds since a moment: a time the server gave, counted on the server's clock
 * (so a browser whose clock is off never calls a healthy send stalled), or a moment of
 * this page.
 */
function secondsSince(at: string | number): number {
  const elapsed = typeof at === 'number' ? now.value - at : now.value + skew - Date.parse(at)
  return Math.max(0, Math.floor(elapsed / 1000))
}

/** "az önce" for the first seconds, then "12 sn önce" (the ux-reviewer's U17). */
function ago(at: string | number): string {
  const s = secondsSince(at)
  return s < 5 ? 'az önce' : `${formatElapsed(s)} önce`
}

/** "SMS", and "e-posta" inside a sentence, "E-posta" at its start. */
function channelName(ch: Channel, first: boolean): string {
  return ch === 'sms' ? 'SMS' : first ? 'E-posta' : 'e-posta'
}

/** A count and its word, kept on one line by the template ("246 kişiye"). */
const n = (v: number) => number.format(v)

const channels = computed(() => stats.value?.channels ?? [])
const sum = (pick: (c: ChannelStats) => number) => channels.value.reduce((t, c) => t + pick(c), 0)
const notSentOf = (c: ChannelStats) => c.failed + c.failed_validation + c.skipped_no_consent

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
  if (unreachable.value) {
    return s
      ? `son bilgi ${ago(fetchedAt.value)}`
      : secondsSince(failingSince.value) < 5
        ? 'az önce'
        : `${formatElapsed(secondsSince(failingSince.value))} süredir`
  }
  if (!s) {
    return ''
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
    return `son gönderim ${ago(s.last_sent_at)}`
  }
  return secondsSince(s.approved_at) < 5
    ? 'az önce'
    : `onaydan bu yana ${formatElapsed(secondsSince(s.approved_at))}`
})

/** How long a send may go without a message out before the screen calls it stalled. */
const STALL_SECONDS = 60

/**
 * Messages wait, and none has gone out for a minute: since approval for a send that has
 * not started, since the last accepted message for one that has (the ux-reviewer's U18
 * and the user's decision, 2026-12-01). The worker's heartbeat (slice 7) will say why.
 */
const stalled = computed(() => {
  const s = stats.value
  if (!s || unreachable.value || state.value === 'completed') {
    return false
  }
  const waiting = sum((c) => c.queued + c.retrying + c.sending) > 0
  return waiting && secondsSince(s.last_sent_at ?? s.approved_at) >= STALL_SECONDS
})

/** The approved people per channel, from the approval: "SMS 246 kişiye, e-posta 286 kişiye". */
const approvedPeople = computed(() =>
  approved.map((ch, i) => `${channelName(ch, i === 0)} ${n(frozen[ch] ?? 0)} kişiye`).join(', '),
)

/** One line, per channel, in people (the unit every count on the step has). */
const progress = computed(() => {
  const parts = channels.value.map(
    (c, i) => `${channelName(c.channel, i === 0)} ${n(c.frozen)} kişiden ${n(c.accepted)} kişiye`,
  )
  return `${parts.join(', ')} gönderildi`
})

/**
 * One line per channel: the approved people, how many got it (and the SMS that went
 * out), how many did not (the user's decision on the ux-reviewer's U2, 2026-12-01):
 * "SMS: onaylanan 246 kişiden 240 kişiye 251 SMS gönderildi, 6 kişiye gönderilmedi."
 */
const outcome = computed(() =>
  channels.value.map((c) => {
    const name = channelName(c.channel, true)
    const what = c.channel === 'sms' ? ` ${n(c.sms_sent ?? 0)} SMS` : ''
    const missed = notSentOf(c)
    if (missed === 0 && c.unknown === 0) {
      return `${name}: onaylanan ${n(c.frozen)} kişinin hepsine${what} gönderildi.`
    }
    if (c.accepted === 0 && c.unknown === 0) {
      return `${name}: onaylanan ${n(c.frozen)} kişinin hiçbirine gönderilmedi.`
    }
    // Messages whose outcome stayed unknown may have gone out: said apart, never as not
    // sent (the user's decision, 2026-12-01).
    const clauses = [
      ...(c.accepted > 0 ? [`${n(c.accepted)} kişiye${what} gönderildi`] : []),
      ...(missed > 0 ? [`${n(missed)} kişiye gönderilmedi`] : []),
      ...(c.unknown > 0 ? [`${n(c.unknown)} kişinin sonucu bilinmiyor`] : []),
    ]
    return `${name}: onaylanan ${n(c.frozen)} kişiden ${clauses.join(', ')}.`
  }),
)

/**
 * More did not get the message than got it, in some channel: the send is complete but
 * mostly failed, so its status takes the warning tone (the ux-reviewer's U11). Not red:
 * there is nothing the marketer can fix on this screen.
 */
const mostlyFailed = computed(() => channels.value.some((c) => notSentOf(c) > c.accepted))

/** Some recipients' names made the SMS more than one message (FR-CNT-10). */
const moreSMS = computed(() =>
  channels.value.some((c) => c.channel === 'sms' && (c.sms_sent ?? 0) > c.accepted),
)

/** Each way a message ended without going out, per channel, when it happened. */
const notSent = computed(() => {
  const rows: { key: string; label: string; value: number; note: string }[] = []
  for (const c of channels.value) {
    const name = channelName(c.channel, true)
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
      {
        kind: 'unknown',
        value: c.unknown,
        label: `${name} sonucu bilinmiyor`,
        note: 'Sağlayıcı son denemelere yanıt vermedi; mesaj gitmiş olabilir.',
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

/** The heading of the rows below the result. */
const restHeading = computed(() =>
  channels.value.some((c) => c.unknown > 0)
    ? 'Gönderilmeyen ya da sonucu bilinmeyen kişiler ve nedenleri aşağıda; bu kişilere yeniden gönderilmez.'
    : 'Gönderilmeyen kişiler ve nedenleri aşağıda; bu kişilere yeniden gönderilmez.',
)

const accepted =
  '“Gönderildi”, sağlayıcının mesajı kabul ettiği anlamına gelir; alıcıya ulaşıp ulaşmadığı ayrıca bildirilmiyor.'

/**
 * While it sends, what did not go out yet and what waits for a retry, per channel, in
 * people (the ux-reviewer's U14): "SMS 2 kişiye gönderilmedi, 4 kişiye yeniden
 * denenecek."
 */
const sendingNote = computed(() => {
  const parts = channels.value.flatMap((c, i) => {
    const said = [
      ...(notSentOf(c) > 0 ? [`${n(notSentOf(c))} kişiye gönderilmedi`] : []),
      ...(c.retrying > 0 ? [`${n(c.retrying)} kişiye yeniden denenecek`] : []),
    ]
    return said.length > 0 ? [`${channelName(c.channel, i === 0)} ${said.join(', ')}`] : []
  })
  if (parts.length === 0) {
    return accepted
  }
  const line = parts.join('; ')
  return `${accepted} ${line.charAt(0).toLocaleUpperCase('tr')}${line.slice(1)}.`
})

/** The progress as last known, while the state cannot be read (the ux-reviewer's U13). */
const lastKnown = computed(
  () => `Son bilgiye göre ${progress.value.replace(/gönderildi$/, 'gönderilmişti')}.`,
)

const completedNote = computed(() =>
  moreSMS.value
    ? `${accepted} Bazı alıcıların adındaki harfler yüzünden mesaj birden fazla SMS olarak gitti.`
    : accepted,
)

/**
 * A sentence in pieces, so that a count stays on one line with its word and "e-posta"
 * is never broken at its hyphen (the ux-reviewer's U12).
 */
function pieces(line: string): { text: string; keep: boolean }[] {
  return line
    .split(/(\d[\d.]*\s\S+|[Ee]-posta)/)
    .filter((t) => t !== '')
    .map((t) => ({ text: t, keep: /^(\d|[Ee]-posta)/.test(t) }))
}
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
        <span class="t-sm t-muted t-num">{{ time }}</span>
      </p>
      <p class="t-body send-progress-line">
        Gönderim bundan etkilenmez; durum gelince burada görünür.
      </p>
      <p class="t-sm t-muted t-num send-progress-line">
        <span
          v-for="(p, i) in pieces(`${approvedPeople} gönderilmek üzere onaylandı.`)"
          :key="i"
          :class="{ 'send-progress-keep': p.keep }"
          >{{ p.text }}</span
        >
      </p>
    </div>

    <template v-else>
      <div class="send-progress-state">
        <p class="send-progress-status">
          <span aria-live="polite">
            <UiStatus v-if="unreachable" tone="info">Durum alınamıyor</UiStatus>
            <UiStatus v-else-if="state === 'completed'" :tone="mostlyFailed ? 'warning' : 'success'"
              >Tamamlandı</UiStatus
            >
            <UiStatus v-else-if="stalled" tone="warning">Bekliyor</UiStatus>
            <UiStatus v-else-if="state === 'sending'" tone="info">Gönderiliyor</UiStatus>
            <UiStatus v-else tone="info">Sırada</UiStatus>
          </span>
          <span v-if="time" class="t-sm t-muted t-num">{{ time }}</span>
        </p>

        <!-- The state cannot be read: what that means for the send comes first, then the
             last numbers, as last known (the ux-reviewer's U13). -->
        <template v-if="unreachable">
          <p class="t-body send-progress-line">
            Gönderim bundan etkilenmez; durum gelince burada görünür.
          </p>
          <p class="t-sm t-muted t-num send-progress-line">
            <span
              v-for="(p, i) in pieces(lastKnown)"
              :key="i"
              :class="{ 'send-progress-keep': p.keep }"
              >{{ p.text }}</span
            >
          </p>
        </template>
        <p v-if="stalled" class="t-body send-progress-line">
          {{
            state === 'queued'
              ? 'Gönderim henüz başlamadı. Sırada bekleyen mesajlar kaybolmaz; gönderim başlayınca gider.'
              : 'Mesaj gitmiyor. Sırada bekleyen mesajlar kaybolmaz; gönderim kaldığı yerden sürer.'
          }}
        </p>
        <template v-if="state === 'queued'">
          <p class="t-body t-num send-progress-line">
            <span
              v-for="(p, i) in pieces(
                `${approvedPeople} gönderilmek üzere sırada; henüz hiçbir şey gönderilmedi.`,
              )"
              :key="i"
              :class="{ 'send-progress-keep': p.keep }"
              >{{ p.text }}</span
            >
          </p>
        </template>
        <template v-else-if="state === 'sending'">
          <p class="t-body t-num send-progress-line">
            <span
              v-for="(p, i) in pieces(`${progress}.`)"
              :key="i"
              :class="{ 'send-progress-keep': p.keep }"
              >{{ p.text }}</span
            >
          </p>
          <p class="t-sm t-muted t-num send-progress-line">
            <span
              v-for="(p, i) in pieces(sendingNote)"
              :key="i"
              :class="{ 'send-progress-keep': p.keep }"
              >{{ p.text }}</span
            >
          </p>
        </template>
        <template v-else>
          <p v-for="line in outcome" :key="line" class="t-lead t-num send-progress-line">
            <span
              v-for="(p, i) in pieces(line)"
              :key="i"
              :class="{ 'send-progress-keep': p.keep }"
              >{{ p.text }}</span
            >
          </p>
          <p class="t-sm t-muted send-progress-line">{{ completedNote }}</p>
        </template>
      </div>

      <div v-if="state === 'completed' && notSent.length > 0" class="send-progress-rest">
        <p class="t-body send-progress-line">
          {{ restHeading }}
        </p>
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
        <RouterLink to="/">Yeni kampanya başlat</RouterLink>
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

/* A count and its word, and "e-posta", stay on one line (U12). */
.send-progress-keep {
  white-space: nowrap;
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
