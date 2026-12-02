<script setup lang="ts">
// The live dashboard of an approved campaign (SPEC §4.1 steps 6 and 7, FR-OBS-01,
// FR-SND-09, D-26). The "Gönderim" step is the dashboard: the page follows the send's
// event stream, which brings every change within a second, and closes it once the
// campaign completed.
//
// On top, the send's state in one shape (the ux-reviewer's U3, slice 5): a status word,
// a time that moves only when the send does, and a sentence. The word says what the
// send waits for, the first match winning (D-26): the worker stopped ("Durdu", with a
// banner that says what to do); the campaign's messages go out ("Gönderiliyor"); other
// campaigns' messages go first ("Sırada"); nothing went out for a minute ("Bekliyor",
// with the cause the numbers show). The sentence says each channel's part, so a channel
// that waits behind other campaigns never reads as "0 sent" (round 1's U1). Once
// completed, one line per channel says the result (the user's decision on slice 5's U2).
//
// Below, the counts in one table, a column per channel (the user's decision 2A; round
// 1's U4): every count keeps its row at zero, so the same count of both channels sits on
// one line and nothing jumps while the send runs; the kinds of "not sent" sit under it,
// quieter. Then, per channel, one quiet line with the throughput, the provider's rate
// limit (429) and a pause, which never changes the word: at the default 1% 429 a
// channel pauses for a moment about once a second.
//
// Only the status word is announced as it changes, and the totals at most every 5 s
// (NFR-A11Y-01): the numbers change every second, which a screen reader must not read
// out each time.
//
// A scheduled send (B-1, D-29) waits as "Zamanlandı", with when it starts in the
// display zone and how long until then. Its time passed while the worker was not
// running: "Gecikti", with the cause and what happens when the worker is back; nothing
// expires by itself. Until the worker takes the first message, "Gönderimi iptal et"
// cancels it, after a question that says what a cancel means. A cancelled send says
// that nothing was sent.
import { computed, nextTick, onBeforeUnmount, shallowRef, useTemplateRef, watch } from 'vue'
import {
  ApiError,
  cancelSend,
  isFinal,
  type Channel,
  type ChannelCounts,
  type ChannelStats,
  type SendStats,
} from '../api/campaigns'
import { formatElapsed, formatLasting } from '../composables/useElapsed'
import { capital, pieces } from '../composables/pieces'
import { formatAhead, formatWallAt, wallTime, zoneName } from '../composables/useSchedule'
import { useSendStream } from '../composables/useSendStream'
import UiBanner from './ui/UiBanner.vue'
import UiButton from './ui/UiButton.vue'
import UiCountTable, { type CountRow } from './ui/UiCountTable.vue'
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
  () => stats.value !== null && isFinal(stats.value.status),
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

function secondsUntil(at: string): number {
  return (Date.parse(at) - (now.value + skew())) / 1000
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

/** A count, formatted for tr-TR; the template keeps it on one line with its word. */
const n = (v: number) => number.format(v)

const channels = computed(() => stats.value?.channels ?? [])
const sum = (pick: (c: ChannelStats) => number) => channels.value.reduce((t, c) => t + pick(c), 0)
const notSentOf = (c: ChannelStats) =>
  c.failed + c.failed_validation + c.skipped_no_consent + c.cancelled
const waitingOf = (c: ChannelStats) => c.queued + c.retrying + c.sending
const pausedNow = (c: ChannelStats) => c.paused_until !== null && secondsUntil(c.paused_until) > 0

/** Something of the campaign was tried: the worker has reached it. */
const tried = computed(
  () =>
    sum(
      (c) =>
        c.sending +
        c.retrying +
        c.accepted +
        c.failed +
        c.failed_validation +
        c.skipped_no_consent +
        c.unknown,
    ) > 0,
)

/**
 * A scheduled send the worker has not started (B-1): it can still be cancelled, also
 * once its time has passed. The campaign stays approved until the first claim.
 */
const waitsToStart = computed(
  () => stats.value?.status === 'approved' && stats.value.send_at !== null && !tried.value,
)
/** Since when the send could go: its time, or the approval for a send on approval. */
const dueSince = computed(() => stats.value?.send_at ?? stats.value?.approved_at ?? '')
/**
 * The campaign's own messages go out: some were accepted in the last 10 s. A message on
 * its way is not enough, since a provider that holds every call until it times out keeps
 * one on its way all the time while nothing goes out (the slice-reviewer's finding 5).
 */
const moving = computed(() => channels.value.some((c) => c.throughput > 0))
/** The channels that wait behind other campaigns' messages. */
const behind = computed(() => channels.value.filter((c) => waitingOf(c) > 0 && c.ahead > 0))
/** The channels that wait while a 429 pause lasts. */
const pausedWaiting = computed(() => channels.value.filter((c) => waitingOf(c) > 0 && pausedNow(c)))

/** How long a send may go without a message out before the screen calls it stalled. */
const STALL_SECONDS = 60

type Phase =
  | 'scheduled'
  | 'late'
  | 'queued'
  | 'behind'
  | 'sending'
  | 'stalled'
  | 'stopped'
  | 'completed'
  | 'cancelled'
const phase = computed<Phase>(() => {
  const s = stats.value
  if (s?.status === 'completed') {
    return 'completed'
  }
  if (s?.status === 'cancelled') {
    return 'cancelled'
  }
  if (waitsToStart.value && s?.send_at && secondsUntil(s.send_at) > 0) {
    return 'scheduled'
  }
  if (s?.worker.stale) {
    // A scheduled send whose time passed without a start is late, not stopped.
    return waitsToStart.value ? 'late' : 'stopped'
  }
  if (moving.value) {
    return 'sending'
  }
  if (behind.value.length > 0) {
    return 'behind'
  }
  if (s && sum(waitingOf) > 0 && secondsSince(s.last_sent_at ?? dueSince.value) >= STALL_SECONDS) {
    return 'stalled'
  }
  return tried.value ? 'sending' : 'queued'
})

/** The worker is not signalling while the send has not ended: the banner says so. */
const workerDown = computed(
  () => stats.value !== null && stats.value.worker.stale && !isFinal(stats.value.status),
)

/** The time beside the status word, which moves only when the send does. */
const time = computed(() => {
  const s = stats.value
  if (unreachable.value) {
    if (s) {
      return `son bilgi ${ago(receivedAt.value)}`
    }
    const out = secondsSince(failingSince.value)
    return out < 5 ? 'henüz bilgi gelmedi' : `${formatLasting(out)} bilgi gelmiyor`
  }
  if (!s) {
    return ''
  }
  const ended =
    phase.value === 'completed'
      ? s.completed_at
      : phase.value === 'cancelled'
        ? s.cancelled_at
        : null
  if (phase.value === 'completed' || phase.value === 'cancelled') {
    return ended
      ? new Intl.DateTimeFormat('tr-TR', {
          dateStyle: 'long',
          timeStyle: 'short',
          timeZone: s.zone || undefined,
        }).format(new Date(ended))
      : ''
  }
  if (phase.value === 'scheduled' && s.send_at) {
    return `${formatAhead(secondsUntil(s.send_at))} sonra`
  }
  if (phase.value === 'stopped' && s.worker.last_beat_at) {
    // How long the worker has been silent; the banner says what that means.
    return formatLasting(secondsSince(s.worker.last_beat_at))
  }
  if (tried.value && s.last_sent_at) {
    return `son gönderim ${ago(s.last_sent_at)}`
  }
  if (s.send_at) {
    // A scheduled send counts from its time, not from the approval days before.
    return secondsSince(s.send_at) < 5
      ? 'az önce'
      : `gönderim zamanından bu yana ${formatAhead(secondsSince(s.send_at))}`
  }
  return secondsSince(s.approved_at) < 5
    ? 'az önce'
    : `onaydan bu yana ${formatElapsed(secondsSince(s.approved_at))}`
})

/**
 * The sentences of a send that has not started yet (B-1): when it starts, or that its
 * time passed and why; then what waiting means for the audience, or what the marketer
 * can do about a late send. What happens when the worker is back is the banner's.
 */
const waitingLines = computed(() => {
  const s = stats.value
  if (!s?.send_at) {
    return []
  }
  // "3 Aralık Perşembe 09:30'da", in short sentences (the user's rule: no semicolon).
  const when = formatWallAt(wallTime(Date.parse(s.send_at), s.zone))
  const zone = zoneName(s.zone)
  if (phase.value === 'scheduled') {
    return [
      `${approvedPeople.value} gönderilmek üzere onaylandı. Gönderim ${when} (${zone}) başlayacak.`,
      'Kitle onay anında belirlendi. Sonradan kimse eklenmez ve iznini geri alan kişiye mesaj gitmez.',
    ]
  }
  if (phase.value === 'late') {
    return [
      `${approvedPeople.value} gönderilmek üzere onaylandı. Gönderim ${when} (${zone}) başlayacaktı, ama gönderim servisinden haber alınamadığı için henüz hiçbir şey gönderilmedi.`,
      'Geç gitmesini istemiyorsanız gönderimi iptal edin.',
    ]
  }
  return []
})

/** The approved people per channel, from the approval: "SMS 246 kişiye, e-posta 286 kişiye". */
const approvedPeople = computed(() =>
  approved.map((ch, i) => `${channelName(ch, i === 0)} ${n(frozen[ch] ?? 0)} kişiye`).join(', '),
)

/** The channels that sent, in one clause: "SMS 246 kişiden 200 kişiye gönderildi". */
const sentClause = computed(() => {
  const sent = channels.value.filter((c) => c.accepted > 0)
  return sent.length === 0
    ? ''
    : `${sent.map((c) => `${channelName(c.channel, false)} ${n(c.frozen)} kişiden ${n(c.accepted)} kişiye`).join(', ')} gönderildi`
})

/**
 * What the send has done so far, a sentence per part: what went out, then each channel
 * that did not send yet or waits (no semicolons in UI copy, ui-taste). A channel that
 * sent nothing yet says why when it waits behind other campaigns (round 1's U1), unless
 * the whole send waits so (then the next sentence says it once, with both counts).
 */
const sofar = computed(() => {
  if (!tried.value) {
    return `${approvedPeople.value} gönderilmek üzere sırada. Henüz hiçbir şey gönderilmedi.`
  }
  const parts = sentClause.value ? [sentClause.value] : []
  // A channel that sent some and whose rest waits behind other campaigns says so too.
  for (const c of channels.value.filter((c) => c.accepted > 0)) {
    if (phase.value !== 'behind' && waitingOf(c) > 0 && c.ahead > 0) {
      parts.push(
        `${channelName(c.channel, false)} için kalanlar sırada, önce başka kampanyaların ${n(c.ahead)} mesajı gidecek`,
      )
    }
  }
  for (const c of channels.value.filter((c) => c.accepted === 0)) {
    const name = channelName(c.channel, false)
    if (phase.value !== 'behind' && waitingOf(c) > 0 && c.ahead > 0) {
      parts.push(`${name} sırada, önce başka kampanyaların ${n(c.ahead)} mesajı gidecek`)
    } else if (c.failed > 0 || c.retrying > 0) {
      // The provider refuses this channel while the other one sends: the word stays
      // "Gönderiliyor", so the channel's part says why (the ux-reviewer's R2).
      parts.push(
        c.retrying > 0
          ? `${name} henüz kimseye gönderilmedi, sağlayıcı şimdiye kadar kabul etmedi ve yeniden deneniyor`
          : `${name} henüz kimseye gönderilmedi, sağlayıcı şimdiye kadar kabul etmedi`,
      )
    } else {
      parts.push(`${name} henüz kimseye gönderilmedi`)
    }
  }
  return `${parts.map(capital).join('. ')}.`
})

/** The progress as last known, while the state cannot be read (the ux-reviewer's U13). */
const lastKnown = computed(() =>
  sentClause.value
    ? `Son bilgiye göre ${sentClause.value.replace(/gönderildi$/, 'gönderilmişti')}.`
    : 'Son bilgiye göre henüz hiçbir şey gönderilmemişti.',
)

/** Why a send waits, after its progress: other campaigns first, or what holds it. */
const waitReason = computed(() => {
  if (phase.value === 'behind') {
    const counts = behind.value
      .map((c, i) => `${channelName(c.channel, i === 0)} ${n(c.ahead)}`)
      .join(', ')
    return `Önce başka kampanyaların mesajları gidecek (${counts}). Sıra gelince gönderim ${tried.value ? 'devam eder' : 'başlar'}.`
  }
  if (phase.value !== 'stalled') {
    return ''
  }
  const paused = pausedWaiting.value
  if (paused.length > 0) {
    // The pause said once, here, with how long it still lasts (round 2's N2).
    const names = paused.map((c, i) => channelName(c.channel, i === 0)).join(' ve ')
    const left = Math.max(...paused.map((c) => Math.ceil(secondsUntil(c.paused_until ?? ''))))
    return `Sağlayıcı yavaşlama istedi. ${names} gönderimi ${formatElapsed(left)} sonra devam eder. Sırada bekleyen mesajlar kaybolmaz.`
  }
  if (sum((c) => c.retrying) > 0) {
    return 'Sağlayıcı mesajları kabul etmiyor, gönderim yeniden deneniyor. Sırada bekleyen mesajlar kaybolmaz.'
  }
  return tried.value
    ? 'Mesaj gitmiyor. Sırada bekleyen mesajlar kaybolmaz ve gönderim kaldığı yerden devam eder.'
    : 'Sırada bekleyen mesajlar kaybolmaz ve gönderim başlayınca gider.'
})

/** The banner of a worker that stopped (A-23), with the one thing to do (round 1's U3). */
const stoppedTitle = computed(() => {
  const at = stats.value?.worker.last_beat_at
  if (!at) {
    return 'Gönderim servisi çalışmıyor.'
  }
  // A send that has not started shows its own time beside the word, so the silence,
  // which "two minutes" counts from, goes in the title (the ux-reviewer's U6, B-1).
  return waitsToStart.value
    ? `Gönderim servisinden ${formatLasting(secondsSince(at))} haber alınamıyor.`
    : 'Gönderim servisinden haber alınamıyor.'
})

/**
 * How long a silence may last before the banner asks outright for the technical team: a
 * restart of the database or of the worker ends within it; the worker does not restart
 * by itself after that (round 2's N3).
 */
const ASK_AFTER_SECONDS = 120

/**
 * What a stopped worker means for this send: a send that sent some goes on where it
 * stopped, one that has not started starts, and one whose time has not come is late if
 * the worker is not back by then (B-1).
 */
const stoppedText = computed(() => {
  if (phase.value === 'scheduled') {
    return 'Servis gönderim zamanına kadar düzelirse gönderim zamanında başlar. Düzelmezse servis yeniden çalışınca başlar ve bu pano kendiliğinden güncellenir.'
  }
  return waitsToStart.value
    ? 'Sırada bekleyen mesajlar kaybolmaz. Servis yeniden çalışınca gönderim başlar ve bu pano kendiliğinden güncellenir.'
    : 'Sırada bekleyen mesajlar kaybolmaz. Servis yeniden çalışınca gönderim kaldığı yerden devam eder ve bu pano kendiliğinden güncellenir.'
})

// The cancel of a scheduled send (B-1): a question that says what it means comes first,
// then the cancel itself. The stream brings the cancelled state within a second.
const confirming = shallowRef(false)
const cancelling = shallowRef(false)
const cancelError = shallowRef<{ tone: 'info' | 'danger'; text: string } | null>(null)
/**
 * The server said the send started meanwhile: the cancel is gone at once, before the
 * stream brings the sending state, so the screen never offers what it just refused (U2).
 */
const startedMeanwhile = shallowRef(false)
/** The cancel can be offered: the send waits to start, and the server did not say otherwise. */
const cancellable = computed(() => waitsToStart.value && !startedMeanwhile.value)
const keepButton = useTemplateRef<InstanceType<typeof UiButton>>('keep')
const cancelActions = useTemplateRef<HTMLElement>('cancelActions')

/**
 * Opens the question, and takes the focus to its safe answer, in view on a phone too:
 * the answers stop short of the screen's bottom edge, where a browser's toolbar can
 * cover them (their scroll margin, the ux-reviewer's R3).
 */
async function askCancel() {
  confirming.value = true
  await nextTick()
  cancelActions.value?.scrollIntoView?.({ block: 'nearest' })
  ;(keepButton.value?.$el as HTMLElement | undefined)?.focus({ preventScroll: true })
}

async function doCancel() {
  cancelling.value = true
  cancelError.value = null
  try {
    await cancelSend(campaignId)
    // Done: "İptal ediliyor…" stays until the stream says cancelled, and the question
    // goes with the cancel that is no longer open.
  } catch (e) {
    cancelling.value = false
    confirming.value = false
    if (e instanceof ApiError && e.code === 'send_started') {
      startedMeanwhile.value = true
      cancelError.value = {
        tone: 'info',
        text: 'Gönderim bu sırada başladığı için iptal edilemedi.',
      }
    } else {
      cancelError.value = {
        tone: 'danger',
        text: `${e instanceof ApiError ? e.message : 'Gönderim iptal edilemedi.'} Gönderim iptal edilmedi.`,
      }
    }
  }
}
watch(waitsToStart, (open) => {
  if (!open) {
    confirming.value = false
    cancelling.value = false
  }
})

/** What the marketer does about a stopped worker, as the silence goes on. */
const stoppedAction = computed(() => {
  const at = stats.value?.worker.last_beat_at
  return at && secondsSince(at) < ASK_AFTER_SECONDS
    ? 'İki dakika içinde düzelmezse teknik ekibe haber verin.'
    : 'Teknik ekibe haber verin.'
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
    const rest = [
      ...(missed > 0 ? [`${n(missed)} kişiye gönderilmedi`] : []),
      ...(c.unknown > 0 ? [`${n(c.unknown)} kişinin sonucu bilinmiyor`] : []),
    ]
    if (c.accepted === 0) {
      // Nobody is known to have got it: said first (round 1's U11), in the one sentence
      // the channel's label heads, "ve" before its last part (the ux-reviewer's U4, 11b).
      const tail = rest.length === 2 ? `, ${rest[0]} ve ${rest[1]}` : ` ve ${rest[0]}`
      return `${name}: onaylanan ${n(c.frozen)} kişiden gönderildiği bilinen kimse yok${tail}.`
    }
    return `${name}: onaylanan ${n(c.frozen)} kişiden ${[`${n(c.accepted)} kişiye${what} gönderildi`, ...rest].join(', ')}.`
  }),
)

/**
 * More did not get the message than got it, in some channel: the send is complete but
 * mostly failed, so its status takes the warning tone (the ux-reviewer's U11). Not red:
 * there is nothing the marketer can fix on this screen.
 */
const mostlyFailed = computed(() => channels.value.some((c) => notSentOf(c) > c.accepted))

const note =
  '“Gönderildi”, sağlayıcının mesajı kabul ettiği anlamına gelir. Mesajın alıcıya ulaşıp ulaşmadığı ayrıca bildirilmiyor.'

/** The table's columns, a channel each. */
const columns = computed(() =>
  channels.value.map((c) => ({ key: c.channel, title: channelName(c.channel, true) })),
)

/** The ways a message ends without going out (SPEC §4.3), each with its reason. */
const KINDS = [
  {
    key: 'failed',
    pick: (c: ChannelStats) => c.failed,
    label: 'Sağlayıcı kabul etmedi',
    note: 'Reddetti ya da her denemede hata verdi.',
  },
  {
    key: 'failed_validation',
    pick: (c: ChannelStats) => c.failed_validation,
    label: 'Karakter sınırını aştı',
    note: 'Onaydan sonra adı değişti ve mesaj uzadı.',
  },
  {
    key: 'skipped_no_consent',
    pick: (c: ChannelStats) => c.skipped_no_consent,
    label: 'İzni geri çekildi',
    note: 'Onaydan sonra bu kanaldan mesaj istemediğini bildirdi.',
  },
  {
    // The sentence above says why (B-1), so the row needs no note of its own.
    key: 'cancelled',
    pick: (c: ChannelStats) => c.cancelled,
    label: 'İptal edildi',
    note: undefined,
  },
] as const

/**
 * The counts, a row each, every one present at zero (round 1's U4): the approved base,
 * sent (with the SMS that went out under it), still to send (with the retries), outcome
 * unknown, and not sent last, with its kinds under it, so a kind that appears adds a
 * row at the bottom and moves no other count.
 */
const rows = computed<CountRow[]>(() => {
  const cs = channels.value
  const cells = (pick: (c: ChannelStats) => number) => cs.map((c) => n(pick(c)))
  const done = phase.value === 'completed' || phase.value === 'cancelled'
  const moreSMS = cs.some((c) => c.channel === 'sms' && (c.sms_sent ?? 0) > c.accepted)
  const list: CountRow[] = [
    { key: 'frozen', label: 'Onaylanan', cells: cells((c) => c.frozen), unit: 'kişi' },
    { key: 'accepted', label: 'Gönderildi', cells: cells((c) => c.accepted), unit: 'kişi' },
  ]
  if (cs.some((c) => c.channel === 'sms')) {
    // More SMS than people says why, beside the number (round 1's U2).
    list.push({
      key: 'sms_sent',
      label: 'Giden SMS',
      note: moreSMS
        ? 'Bazı alıcıların adındaki harfler yüzünden mesaj birden fazla SMS oldu.'
        : undefined,
      quiet: true,
      cells: cs.map((c) => (c.channel === 'sms' ? n(c.sms_sent ?? 0) : null)),
      unit: 'SMS',
    })
  }
  list.push({ key: 'waiting', label: 'Gönderilecek', cells: cells(waitingOf), unit: 'kişi' })
  if (!done) {
    list.push({
      key: 'retrying',
      label: 'Yeniden denenecek',
      quiet: true,
      cells: cells((c) => c.retrying),
      unit: 'kişi',
    })
  }
  list.push(
    {
      key: 'unknown',
      label: 'Sonucu bilinmiyor',
      note:
        sum((c) => c.unknown) > 0 ? 'Sağlayıcı yanıt vermedi. Mesaj gitmiş olabilir.' : undefined,
      cells: cells((c) => c.unknown),
      unit: 'kişi',
    },
    { key: 'not_sent', label: 'Gönderilmedi', cells: cells(notSentOf), unit: 'kişi' },
  )
  for (const k of KINDS) {
    if (cs.some((c) => k.pick(c) > 0)) {
      list.push({
        key: k.key,
        label: k.label,
        note: k.note,
        quiet: true,
        cells: cells(k.pick),
        unit: 'kişi',
      })
    }
  }
  return list
})

/**
 * Per channel, one quiet line: how fast it goes or that it pauses now, while the state
 * is live (round 1's U6), and how often the provider's rate limit held it.
 */
const channelLines = computed(() => {
  const done = phase.value === 'completed' || phase.value === 'cancelled'
  const live = !done && !unreachable.value
  return channels.value.flatMap((c) => {
    // A stalled send says its pause once, in the sentence above (round 2's N2).
    const pausing = live && pausedNow(c) && phase.value !== 'stalled'
    let moving = ''
    if (live && !pausedNow(c) && c.throughput >= 1) {
      moving = `saniyede ${n(Math.round(c.throughput))} kişiye gönderiliyor (son 10 saniye)`
    } else if (live && !pausedNow(c) && c.throughput > 0) {
      moving = `son 10 saniyede ${n(Math.round(c.throughput * 10))} kişiye gönderildi`
    }
    // The count is of the provider's 429 answers, not of pauses: the calls in flight can
    // get several for one pause (D-26), so no pause is claimed per answer (finding 3).
    let limited = ''
    if (c.rate_limited === 1) {
      limited = done
        ? 'sağlayıcının hız sınırına bir kez takıldı, kısa bir ara verildi'
        : 'sağlayıcının hız sınırına bir kez takıldı'
    } else if (c.rate_limited > 1) {
      limited = done
        ? `sağlayıcının hız sınırına ${n(c.rate_limited)} kez takıldı, kısa aralar verildi`
        : `sağlayıcının hız sınırına ${n(c.rate_limited)} kez takıldı`
    }
    // A pause says its cause first, as the finished line does ("takıldı, kısa aralar
    // verildi"). Otherwise "ve" joins the speed and the limit (the ux-reviewer's U7, 11b).
    const said = pausing
      ? [limited, 'şu an kısa bir ara veriliyor'].filter(Boolean).join(', ')
      : [moving, limited].filter(Boolean).join(' ve ')
    return said === ''
      ? []
      : [{ key: c.channel, text: `${channelName(c.channel, true)}: ${said}.` }]
  })
})

/** The sentence under the table, once nothing more happens to what did not go out. */
const restLine = computed(() => {
  if (phase.value !== 'completed' || sum((c) => notSentOf(c) + c.unknown) === 0) {
    return ''
  }
  return sum((c) => c.unknown) > 0
    ? 'Gönderilmeyen ya da sonucu bilinmeyen kişilere yeniden gönderilmez.'
    : 'Gönderilmeyen kişilere yeniden gönderilmez.'
})

// The totals, announced at most every 5 s (NFR-A11Y-01).
const ANNOUNCE_MS = 5000
const totals = computed(() => {
  if (!stats.value || unreachable.value || !tried.value) {
    return ''
  }
  return phase.value === 'completed' ? outcome.value.join(' ') : sofar.value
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
</script>

<template>
  <div class="send-board">
    <p class="visually-hidden" aria-live="polite">{{ announced }}</p>

    <!-- Loading keeps the shape of what comes: the state's lines, then the table. -->
    <template v-if="stats === null && !unreachable">
      <UiSkeleton label="Gönderim durumu yükleniyor" :lines="3" />
      <div class="send-board-table-skeleton"><UiSkeleton :lines="16" /></div>
    </template>

    <div v-else-if="stats === null" class="send-board-state">
      <p class="send-board-status">
        <span aria-live="polite"><UiStatus tone="info">Durum alınamıyor</UiStatus></span>
        <span class="t-sm t-muted t-num">{{ time }}</span>
      </p>
      <p class="t-body send-board-line">
        Gönderim bundan etkilenmez. Durum gelince burada görünür.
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
      <UiBanner v-if="workerDown && !unreachable" tone="warning" :title="stoppedTitle">
        <p>{{ stoppedText }} {{ stoppedAction }}</p>
      </UiBanner>

      <div class="send-board-state">
        <p class="send-board-status">
          <span aria-live="polite">
            <UiStatus v-if="unreachable" tone="info">Durum alınamıyor</UiStatus>
            <UiStatus v-else-if="phase === 'completed'" :tone="mostlyFailed ? 'warning' : 'success'"
              >Tamamlandı</UiStatus
            >
            <UiStatus v-else-if="phase === 'cancelled'" tone="info">İptal edildi</UiStatus>
            <UiStatus v-else-if="phase === 'scheduled'" tone="info">Zamanlandı</UiStatus>
            <UiStatus v-else-if="phase === 'late'" tone="warning">Gecikti</UiStatus>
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
            Gönderim bundan etkilenmez. Durum gelince burada görünür.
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
        <!-- Cancelled before the start (B-1): the result, then what it means. -->
        <template v-else-if="phase === 'cancelled'">
          <p class="t-lead send-board-line">
            Gönderim başlamadan iptal edildi. Hiçbir mesaj gönderilmedi.
          </p>
          <p class="t-body send-board-line">Bu kampanya yeniden onaylanamaz.</p>
        </template>
        <!-- Not started yet: when it starts, or that its time passed and why (B-1). -->
        <template v-else-if="waitingLines.length > 0">
          <p v-for="line in waitingLines" :key="line" class="t-body t-num send-board-line">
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
          <p v-if="waitReason" class="t-body t-num send-board-line">
            <span
              v-for="(p, i) in pieces(waitReason)"
              :key="i"
              :class="{ 'send-board-keep': p.keep }"
              >{{ p.text }}</span
            >
          </p>
        </template>
        <!-- What "Gönderildi" means, once something can have been sent: before the start
             it would stand between the late send's instruction and its button (U7). -->
        <p
          v-if="!unreachable && phase !== 'cancelled' && !waitsToStart"
          class="t-sm t-muted send-board-line"
        >
          {{ note }}
        </p>
      </div>

      <!-- A send the worker has not started can be cancelled (B-1): the question and what
           a cancel means come before the buttons that answer it. -->
      <div v-if="cancellable && !unreachable" class="send-board-cancel">
        <template v-if="confirming">
          <UiBanner tone="warning" title="Gönderim iptal edilsin mi?">
            <p>
              İptal geri alınamaz. Hiçbir mesaj gönderilmez, göndermek isterseniz yeni bir kampanya
              başlatmanız gerekir.
            </p>
          </UiBanner>
          <div ref="cancelActions" class="send-board-cancel-actions">
            <UiButton variant="primary" :disabled="cancelling" @click="doCancel">{{
              cancelling ? 'İptal ediliyor…' : 'Gönderimi iptal et'
            }}</UiButton>
            <UiButton ref="keep" :disabled="cancelling" @click="confirming = false"
              >Vazgeç</UiButton
            >
          </div>
        </template>
        <p v-else>
          <UiButton @click="askCancel">Gönderimi iptal et</UiButton>
        </p>
      </div>
      <UiBanner v-if="cancelError" :tone="cancelError.tone" :title="cancelError.text" />

      <!-- The counts, a column per channel (the user's decision 2A), then each channel's
           quiet line. -->
      <div class="send-board-counts">
        <UiCountTable caption="Kanal başına gönderim sayıları" :columns="columns" :rows="rows" />
        <div v-if="channelLines.length > 0" class="send-board-channel-lines">
          <p v-for="l in channelLines" :key="l.key" class="t-sm t-muted t-num send-board-line">
            {{ l.text }}
          </p>
        </div>
      </div>

      <p v-if="restLine" class="t-body send-board-line">{{ restLine }}</p>

      <p v-if="phase === 'completed' || phase === 'cancelled'" class="t-body">
        <RouterLink to="/">Yeni kampanya başlat</RouterLink>
      </p>
    </template>
  </div>
</template>

<style scoped>
/* The state, the counts and the next action are groups of one part (ui-taste spacing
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

/* The cancel's question and its buttons are one group (ui-taste spacing table). */
.send-board-cancel {
  display: grid;
  gap: var(--space-3);
  max-width: var(--measure);
}

.send-board-cancel p {
  margin: 0;
}

.send-board-cancel-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
  /* Room below the answers when they scroll into view (R3). */
  scroll-margin-bottom: var(--space-6);
}

/* A count and its word, and "e-posta", stay on one line (U12). */
.send-board-keep {
  white-space: nowrap;
}

/* The table's placeholder: as tall and about as wide as the table (round 3's U10). */
.send-board-table-skeleton {
  max-width: calc(var(--count-label-width) + 4 * var(--count-width));
}

/* The table and its notes are one group. */
.send-board-counts {
  display: grid;
  gap: var(--space-3);
}

.send-board-channel-lines {
  display: grid;
  gap: var(--space-1);
}

.send-board-channel-lines p {
  margin: 0;
}
</style>
