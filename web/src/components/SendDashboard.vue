<script setup lang="ts">
// The live dashboard of an approved campaign (SPEC §4.1 steps 6 and 7, FR-OBS-01,
// FR-SND-09, D-26). The "Gönderim" step is the dashboard: the page follows the send's
// event stream, which brings every change within a second, and closes it once the
// campaign completed.
//
// On top, the send's state in one shape (the ux-reviewer's U3): a status word, a time
// that moves only when the send does, and a sentence. The word says what the send waits
// for, the first match winning (D-26): the worker stopped signalling ("Durdu", with a
// banner); messages go out ("Gönderiliyor"); other campaigns' messages go first
// ("Sırada"); nothing went out for a minute ("Bekliyor", with the cause the numbers
// show). Once completed, one line per channel says the result (the user's decision on
// the ux-reviewer's U2).
//
// Below, per channel, four counts (the user's decision 2A): sent (with the SMS that went
// out, each counted on the text sent, FR-SND-05), waiting (with the retries), not sent
// (each kind apart, quieter), and outcome unknown; then one quiet line with the
// throughput, the provider's rate limit (429) and a pause, which never changes the word:
// at the default 1% 429 a channel pauses for a moment about once a second.
//
// Only the status word is announced as it changes, and the totals at most every 5 s
// (NFR-A11Y-01): the numbers change every second, which a screen reader must not read
// out each time.
import { computed, onBeforeUnmount, shallowRef, watch } from 'vue'
import type { Channel, ChannelCounts, ChannelStats, SendStats } from '../api/campaigns'
import { formatElapsed } from '../composables/useElapsed'
import { useSendStream } from '../composables/useSendStream'
import UiBanner from './ui/UiBanner.vue'
import UiFigure from './ui/UiFigure.vue'
import UiSkeleton from './ui/UiSkeleton.vue'
import UiStatus from './ui/UiStatus.vue'

const {
  campaignId,
  frozen,
  channels: approved,
} = defineProps<{
  campaignId: string
  /** The approval's frozen counts and channels: the send's totals before any state came. */
  frozen: ChannelCounts
  channels: readonly Channel[]
}>()
const emit = defineEmits<{
  /** The send's state, each time it changes. */
  status: [status: SendStats['status']]
}>()

const { stats, unreachable, receivedAt, failingSince, skew } = useSendStream(campaignId)

watch(
  () => stats.value?.status,
  (status) => {
    if (status) {
      emit('status', status)
    }
  },
)

const number = new Intl.NumberFormat('tr-TR')

// The clock the waits are counted with, once a second while the send is not done.
const now = shallowRef(Date.now())
const tick = setInterval(() => {
  now.value = Date.now()
}, 1000)
watch(
  () => stats.value?.status === 'completed',
  (done) => {
    if (done) {
      clearInterval(tick)
    }
  },
)
onBeforeUnmount(() => clearInterval(tick))

/**
 * Whole seconds since a moment: a time the server gave, counted on the server's clock
 * (so a browser whose clock is off never calls a healthy send stalled), or a moment of
 * this page.
 */
function secondsSince(at: string | number): number {
  const elapsed = typeof at === 'number' ? now.value - at : now.value + skew() - Date.parse(at)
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
const waitingOf = (c: ChannelStats) => c.queued + c.retrying + c.sending
const pausedNow = (c: ChannelStats) => c.paused_until !== null && secondsUntil(c.paused_until) > 0

function secondsUntil(at: string): number {
  return (Date.parse(at) - (now.value + skew())) / 1000
}

/** Something of the campaign was tried: the worker has reached it. */
const tried = computed(
  () => sum((c) => c.sending + c.retrying + c.accepted + notSentOf(c) + c.unknown) > 0,
)
/** The campaign's own messages go out: one is on its way, or some went in the last 10 s. */
const moving = computed(() => channels.value.some((c) => c.sending > 0 || c.throughput > 0))
/** Other campaigns' messages that go before this one's, in the channels that wait. */
const ahead = computed(() => sum((c) => (waitingOf(c) > 0 ? c.ahead : 0)))

/** How long a send may go without a message out before the screen calls it stalled. */
const STALL_SECONDS = 60

type Phase = 'queued' | 'behind' | 'sending' | 'stalled' | 'stopped' | 'completed'
const phase = computed<Phase>(() => {
  const s = stats.value
  if (s?.status === 'completed') {
    return 'completed'
  }
  if (s?.worker.stale) {
    return 'stopped'
  }
  if (moving.value) {
    return 'sending'
  }
  if (ahead.value > 0) {
    return 'behind'
  }
  if (s && sum(waitingOf) > 0 && secondsSince(s.last_sent_at ?? s.approved_at) >= STALL_SECONDS) {
    return 'stalled'
  }
  return tried.value ? 'sending' : 'queued'
})

/** The time beside the status word, which moves only when the send does. */
const time = computed(() => {
  const s = stats.value
  if (unreachable.value) {
    return s
      ? `son bilgi ${ago(receivedAt.value)}`
      : secondsSince(failingSince.value) < 5
        ? 'az önce'
        : `${formatElapsed(secondsSince(failingSince.value))} süredir`
  }
  if (!s) {
    return ''
  }
  if (phase.value === 'completed') {
    return s.completed_at
      ? new Intl.DateTimeFormat('tr-TR', {
          dateStyle: 'long',
          timeStyle: 'short',
          timeZone: s.zone || undefined,
        }).format(new Date(s.completed_at))
      : ''
  }
  if (tried.value && s.last_sent_at) {
    return `son gönderim ${ago(s.last_sent_at)}`
  }
  return secondsSince(s.approved_at) < 5
    ? 'az önce'
    : `onaydan bu yana ${formatElapsed(secondsSince(s.approved_at))}`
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

/** What the send has done so far, as one sentence. */
const sofar = computed(() =>
  tried.value
    ? `${progress.value}.`
    : `${approvedPeople.value} gönderilmek üzere sırada; henüz hiçbir şey gönderilmedi.`,
)

/** Why a send waits, after its progress: other campaigns first, or what holds it. */
const waitReason = computed(() => {
  if (phase.value === 'behind') {
    return tried.value
      ? 'Önce başka kampanyaların mesajları gidiyor; sıra gelince gönderim sürer.'
      : 'Önce başka kampanyaların mesajları gidiyor; sıra gelince gönderim başlar.'
  }
  if (phase.value !== 'stalled') {
    return ''
  }
  if (channels.value.some((c) => waitingOf(c) > 0 && pausedNow(c))) {
    return 'Sağlayıcı yavaşlamamızı istedi; gönderim kısa bir aradan sonra sürer. Sırada bekleyen mesajlar kaybolmaz.'
  }
  if (sum((c) => c.retrying) > 0) {
    return 'Sağlayıcı mesajları kabul etmiyor; yeniden deneniyor. Sırada bekleyen mesajlar kaybolmaz.'
  }
  return tried.value
    ? 'Mesaj gitmiyor. Sırada bekleyen mesajlar kaybolmaz; gönderim kaldığı yerden sürer.'
    : 'Gönderim henüz başlamadı. Sırada bekleyen mesajlar kaybolmaz; gönderim başlayınca gider.'
})

/** The banner of a worker that stopped signalling (A-23). */
const stoppedTitle = computed(() => {
  const at = stats.value?.worker.last_beat_at
  return at
    ? `Gönderim servisi yanıt vermiyor; son sinyali ${ago(at)} geldi.`
    : 'Gönderim servisi çalışmıyor.'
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

const accepted =
  '“Gönderildi”, sağlayıcının mesajı kabul ettiği anlamına gelir; alıcıya ulaşıp ulaşmadığı ayrıca bildirilmiyor.'

const note = computed(() =>
  phase.value === 'completed' && moreSMS.value
    ? `${accepted} Bazı alıcıların adındaki harfler yüzünden mesaj birden fazla SMS olarak gitti.`
    : accepted,
)

/** Each way a message ended without going out, in the channel's own rows. */
function notSentKinds(c: ChannelStats) {
  return [
    {
      kind: 'failed',
      value: c.failed,
      label: 'Sağlayıcı kabul etmedi',
      note: 'Reddetti ya da her denemede hata verdi.',
    },
    {
      kind: 'failed_validation',
      value: c.failed_validation,
      label: 'Karakter sınırını aştı',
      note: 'Onaydan sonra adı değişti; mesaj kısaltılmadı.',
    },
    {
      kind: 'skipped_no_consent',
      value: c.skipped_no_consent,
      label: 'İzni geri çekildi',
      note: 'Onaydan sonra bu kanaldan mesaj istemediğini bildirdi.',
    },
  ].filter((k) => k.value > 0)
}

/** The channel's quiet line: what goes first, the throughput, the rate limit, a pause. */
function channelLine(c: ChannelStats): string {
  const done = phase.value === 'completed'
  const said: string[] = []
  if (!done && waitingOf(c) > 0 && c.ahead > 0) {
    said.push(`Önce başka kampanyaların ${n(c.ahead)} mesajı gidecek.`)
  }
  if (!done && c.throughput >= 1) {
    said.push(`Saniyede ${n(Math.round(c.throughput))} mesaj gidiyor (son 10 saniye).`)
  } else if (!done && c.throughput > 0) {
    said.push(`Son 10 saniyede ${n(Math.round(c.throughput * 10))} mesaj gitti.`)
  }
  if (c.rate_limited > 0) {
    said.push(
      done
        ? `Sağlayıcının hız sınırına ${n(c.rate_limited)} kez takıldı; her seferinde kısa bir ara verildi.`
        : `Sağlayıcının hız sınırına ${n(c.rate_limited)} kez takıldı.`,
    )
  }
  if (!done && pausedNow(c)) {
    said.push('Şu an kısa bir ara veriliyor.')
  }
  return said.join(' ')
}

/** The heading of the not-sent and unknown rows, once nothing more happens to them. */
const restLine = computed(() => {
  if (phase.value !== 'completed' || sum((c) => notSentOf(c) + c.unknown) === 0) {
    return ''
  }
  return sum((c) => c.unknown) > 0
    ? 'Gönderilmeyen ya da sonucu bilinmeyen kişilere yeniden gönderilmez.'
    : 'Gönderilmeyen kişilere yeniden gönderilmez.'
})

/** The progress as last known, while the state cannot be read (the ux-reviewer's U13). */
const lastKnown = computed(
  () => `Son bilgiye göre ${progress.value.replace(/gönderildi$/, 'gönderilmişti')}.`,
)

// The totals, announced at most every 5 s (NFR-A11Y-01).
const ANNOUNCE_MS = 5000
const totals = computed(() => {
  if (!stats.value || unreachable.value || !tried.value) {
    return ''
  }
  return phase.value === 'completed' ? outcome.value.join(' ') : `${progress.value}.`
})
const announced = shallowRef('')
let announcedAt = 0
let announceTimer: ReturnType<typeof setTimeout> | undefined
watch(totals, () => {
  if (announceTimer !== undefined) {
    return
  }
  const wait = Math.max(0, announcedAt + ANNOUNCE_MS - Date.now())
  announceTimer = setTimeout(() => {
    announceTimer = undefined
    announced.value = totals.value
    announcedAt = Date.now()
  }, wait)
})
onBeforeUnmount(() => clearTimeout(announceTimer))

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
  <div class="send-board">
    <p class="visually-hidden" aria-live="polite">{{ announced }}</p>

    <!-- Loading keeps the shape of what comes: a status line and a sentence. -->
    <div v-if="stats === null && !unreachable" class="send-board-state">
      <UiSkeleton label="Gönderim durumu yükleniyor" :lines="2" />
    </div>

    <div v-else-if="stats === null" class="send-board-state">
      <p class="send-board-status">
        <span aria-live="polite"><UiStatus tone="info">Durum alınamıyor</UiStatus></span>
        <span class="t-sm t-muted t-num">{{ time }}</span>
      </p>
      <p class="t-body send-board-line">
        Gönderim bundan etkilenmez; durum gelince burada görünür.
      </p>
      <p class="t-sm t-muted t-num send-board-line">
        <span
          v-for="(p, i) in pieces(`${approvedPeople} gönderilmek üzere onaylandı.`)"
          :key="i"
          :class="{ 'send-board-keep': p.keep }"
          >{{ p.text }}</span
        >
      </p>
    </div>

    <template v-else>
      <UiBanner v-if="phase === 'stopped' && !unreachable" tone="warning" :title="stoppedTitle">
        <p>
          Sırada bekleyen mesajlar kaybolmaz; servis yeniden çalışınca gönderim kaldığı yerden
          sürer.
        </p>
      </UiBanner>

      <div class="send-board-state">
        <p class="send-board-status">
          <span aria-live="polite">
            <UiStatus v-if="unreachable" tone="info">Durum alınamıyor</UiStatus>
            <UiStatus v-else-if="phase === 'completed'" :tone="mostlyFailed ? 'warning' : 'success'"
              >Tamamlandı</UiStatus
            >
            <UiStatus v-else-if="phase === 'stopped'" tone="warning">Durdu</UiStatus>
            <UiStatus v-else-if="phase === 'stalled'" tone="warning">Bekliyor</UiStatus>
            <UiStatus v-else-if="phase === 'sending'" tone="info">Gönderiliyor</UiStatus>
            <UiStatus v-else tone="info">Sırada</UiStatus>
          </span>
          <span v-if="time" class="t-sm t-muted t-num">{{ time }}</span>
        </p>

        <!-- The state cannot be read: what that means for the send comes first, then the
             last numbers, as last known (the ux-reviewer's U13). -->
        <template v-if="unreachable">
          <p class="t-body send-board-line">
            Gönderim bundan etkilenmez; durum gelince burada görünür.
          </p>
          <p class="t-sm t-muted t-num send-board-line">
            <span
              v-for="(p, i) in pieces(lastKnown)"
              :key="i"
              :class="{ 'send-board-keep': p.keep }"
              >{{ p.text }}</span
            >
          </p>
        </template>
        <template v-else-if="phase === 'completed'">
          <p v-for="line in outcome" :key="line" class="t-lead t-num send-board-line">
            <span v-for="(p, i) in pieces(line)" :key="i" :class="{ 'send-board-keep': p.keep }">{{
              p.text
            }}</span>
          </p>
        </template>
        <template v-else>
          <p class="t-body t-num send-board-line">
            <span v-for="(p, i) in pieces(sofar)" :key="i" :class="{ 'send-board-keep': p.keep }">{{
              p.text
            }}</span>
          </p>
          <p v-if="waitReason" class="t-body send-board-line">{{ waitReason }}</p>
        </template>
        <p v-if="!unreachable" class="t-sm t-muted send-board-line">{{ note }}</p>
      </div>

      <!-- Per channel, the counts of the send (the user's decision 2A). A heading each,
           not a region: the approved messages below hold the "SMS" and "E-posta"
           regions, and two landmarks of one name would be one too many. -->
      <div class="send-board-channels">
        <div v-for="c in channels" :key="c.channel" class="send-board-channel">
          <div class="send-board-channel-head">
            <h2 class="t-h2">{{ channelName(c.channel, true) }}</h2>
            <span class="t-sm t-muted t-num">onaylanan {{ n(c.frozen) }} kişi</span>
          </div>
          <dl class="send-board-figures">
            <!-- A note only where there is one: a slot left empty would add a line. -->
            <UiFigure label="Gönderildi" :value="n(c.accepted)" unit="kişi">
              <template v-if="c.channel === 'sms'" #default
                >{{ n(c.sms_sent ?? 0) }} SMS gitti.</template
              >
            </UiFigure>
            <UiFigure label="Bekliyor" :value="n(waitingOf(c))" unit="kişi">
              <template v-if="c.retrying > 0" #default
                >{{ n(c.retrying) }} kişiye yeniden denenecek.</template
              >
            </UiFigure>
            <UiFigure label="Gönderilmedi" :value="n(notSentOf(c))" unit="kişi" />
            <UiFigure
              v-for="k in notSentKinds(c)"
              :key="k.kind"
              :label="k.label"
              :value="n(k.value)"
              unit="kişi"
              quiet
              >{{ k.note }}</UiFigure
            >
            <UiFigure label="Sonucu bilinmiyor" :value="n(c.unknown)" unit="kişi">
              <template v-if="c.unknown > 0" #default
                >Sağlayıcı yanıt vermedi; mesaj gitmiş olabilir.</template
              >
            </UiFigure>
          </dl>
          <p v-if="channelLine(c)" class="t-sm t-muted t-num">{{ channelLine(c) }}</p>
        </div>
      </div>

      <p v-if="restLine" class="t-body send-board-line">{{ restLine }}</p>

      <p v-if="phase === 'completed'" class="t-body">
        <RouterLink to="/">Yeni kampanya başlat</RouterLink>
      </p>
    </template>
  </div>
</template>

<style scoped>
/* The state, the channels and the next action are groups of one part (ui-taste spacing
   table). */
.send-board {
  display: grid;
  gap: var(--space-8);
}

.send-board-state {
  display: grid;
  gap: var(--space-2);
}

.send-board-status {
  align-items: baseline;
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1) var(--space-3);
  margin: 0;
}

.send-board-line {
  max-width: var(--measure);
}

/* A count and its word, and "e-posta", stay on one line (U12). */
.send-board-keep {
  white-space: nowrap;
}

/* The channels side by side, each as wide as the other (one channel takes the column);
   stacked on a phone. */
.send-board-channels {
  display: flex;
  gap: var(--space-8);
}

.send-board-channels > * {
  flex: 1 1 0;
  min-width: 0;
}

@media (max-width: 40rem) {
  .send-board-channels {
    flex-direction: column;
  }
}

/* A heading and what it names (ui-taste spacing table), like UiSection. */
.send-board-channel {
  align-content: start;
  display: grid;
  gap: var(--space-3);
}

.send-board-channel-head {
  align-items: baseline;
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1) var(--space-3);
}

.send-board-channel-head h2 {
  margin: 0;
}

.send-board-figures {
  margin: 0;
}
</style>
