<script setup lang="ts">
// The approval step (SPEC §4.1 step 5, FR-APR). The marketer picks the channels, each
// with its count made again when the step opens, reads the messages that will go out,
// and approves. Right above "Onayla" one sentence says, with the numbers, what the
// approval does: the audience is frozen and the messages are queued for sending, and
// nothing approved can change after it (the reviewer's U4).
//
// What can come back instead of an approval, each with nothing approved:
// - the audience grew: the channel rows show the new counts beside the ones the
//   marketer saw, and ask again (ApprovalSummary, FR-APR-05);
// - the messages changed elsewhere: the current ones, named, to read and approve again;
// - a longer name entered the audience and a message no longer fits: the message's edit
//   opens in the messages step, saying why (the user's decision 3A);
// - nobody in the selected channels: the rows show the new zero, and "Onayla" waits;
// - a send time outside the window (the time passed while the step was open): the
//   field says which times it takes.
// "Ne zaman gönderilsin?" is "Hemen" unless the marketer picks a later time (B-1,
// D-29); "Hemen" sends the approval as it always was. A later time is a date and time
// in the display zone, at least 5 minutes and at most 7 days ahead on the server's
// clock, and the sentence above "Onayla" names it and says the audience is frozen now.
// Once approved, the step is the send's live dashboard (SendDashboard), then the
// frozen counts, the time and the approved messages with their real links; the
// audience is never counted live again.
import { computed, onBeforeUnmount, shallowRef, watch } from 'vue'
import {
  ApiError,
  approve,
  CHANNELS,
  getApproval,
  getContent,
  isApproved,
  showAudience,
  type Approval,
  type ApproveAnswer,
  type Campaign,
  type Channel,
  type ChannelCounts,
  type ContentCopy,
  type ContentField,
  type ContentView,
} from '../api/campaigns'
import { LIMITS, smsCost } from '../composables/useLimits'
import { capital, pieces } from '../composables/pieces'
import {
  formatWall,
  formatWallAt,
  sendWindow,
  suggestedTime,
  zoneName,
  wallTime,
  type WallTime,
} from '../composables/useSchedule'
import ApprovalSummary from './ApprovalSummary.vue'
import ContentMessages from './ContentMessages.vue'
import ContentOrigin from './ContentOrigin.vue'
import SendDashboard from './SendDashboard.vue'
import UiBanner from './ui/UiBanner.vue'
import UiButton from './ui/UiButton.vue'
import UiField from './ui/UiField.vue'
import UiSection from './ui/UiSection.vue'
import UiRadioGroup from './ui/UiRadioGroup.vue'
import UiSkeleton from './ui/UiSkeleton.vue'

const { campaign } = defineProps<{ campaign: Campaign }>()
const emit = defineEmits<{
  approved: [answer: ApproveAnswer]
  /** A message no longer fits the frozen audience: open its edit, saying why. */
  editMessage: [open: { channel: Channel; notice: string }]
  back: []
  reload: []
}>()

const number = new Intl.NumberFormat('tr-TR')

const loading = shallowRef(true)
const loadError = shallowRef('')
const view = shallowRef<ContentView | null>(null)
const approval = shallowRef<Approval | null>(null)

// The channels the brief asked for come selected; a brief that named none gets both
// (FR-AUD-10). The marketer can change them.
const requested = campaign.requested_channels.filter((c): c is Channel =>
  (CHANNELS as readonly string[]).includes(c),
)
const fromBrief = requested.length > 0
const selected = shallowRef<Channel[]>(fromBrief ? [...requested] : [...CHANNELS])

// The counts on screen, and when they were made. After the approval counted again, the
// counts the marketer saw before stay beside the new ones.
const counts = shallowRef<ChannelCounts>({})
const previous = shallowRef<ChannelCounts | null>(null)
const countedAt = shallowRef('')
const zone = shallowRef('')
const recounted = shallowRef(false)

/** The server's clock minus this page's, from the count's time (B-1). */
let skew = 0
/** This page's clock, a few times a minute, so the send window moves while the step is open. */
const clock = shallowRef(Date.now())
const ticking = setInterval(() => {
  clock.value = Date.now()
}, 15_000)
onBeforeUnmount(() => clearInterval(ticking))

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    if (isApproved(campaign)) {
      const [a, v] = await Promise.all([getApproval(campaign.id), getContent(campaign.id)])
      approval.value = a
      view.value = v
    } else {
      const [p, v] = await Promise.all([showAudience(campaign.id), getContent(campaign.id)])
      view.value = v
      counts.value = { sms: p.counts?.sms ?? 0, email: p.counts?.email ?? 0 }
      countedAt.value = p.as_of ?? ''
      zone.value = p.zone
      if (p.as_of) {
        // The count's time is the server's: the send window is counted on its clock,
        // from this moment on.
        clock.value = Date.now()
        skew = Date.parse(p.as_of) - clock.value
      }
    }
  } catch (e) {
    loadError.value = e instanceof ApiError ? e.message : 'Onay adımı yüklenemedi.'
  } finally {
    loading.value = false
  }
}
void load()
// Approved elsewhere meanwhile: the page reloads the campaign, and the step shows it.
watch(
  () => campaign.status,
  () => {
    if (isApproved(campaign) && !approval.value) {
      void load()
    }
  },
)

const texts = computed<Record<ContentField, string> | null>(() => {
  const c: ContentCopy | null | undefined = approval.value?.content ?? view.value?.content
  return c
    ? { 'sms.body': c.sms.body, 'email.subject': c.email.subject, 'email.body': c.email.body }
    : null
})
const hash = computed(() => view.value?.content_hash ?? '')

type Banner = { tone: 'info' | 'danger'; title: string; text: string }
const banner = shallowRef<Banner | null>(null)
const changed = shallowRef(false)
const approving = shallowRef(false)

watch(selected, () => {
  banner.value = null
})

const nothing = 'Hiçbir şey onaylanmadı.'

// When the send starts (B-1): "Hemen" unless the marketer picks a later time.
type When = 'now' | 'later'
const WHEN_OPTIONS = [
  { value: 'now', label: 'Hemen' },
  { value: 'later', label: 'İleri bir tarihte' },
] as const
const when = shallowRef<When>('now')
const sendAt = shallowRef<WallTime>('')
/** The server's refusal of the time, until the marketer changes it. */
const sendAtRefused = shallowRef('')

const window_ = computed(() => sendWindow(clock.value + skew, zone.value))

watch(when, (w) => {
  banner.value = null
  if (w === 'later' && sendAt.value === '') {
    sendAt.value = suggestedTime(clock.value + skew, zone.value)
  }
})
watch([when, sendAt], () => {
  sendAtRefused.value = ''
})

/** What is wrong with the picked time, said under its field; empty when it can go. */
const sendAtError = computed(() => {
  if (when.value !== 'later') {
    return ''
  }
  if (sendAtRefused.value) {
    return sendAtRefused.value
  }
  const { earliest, latest } = window_.value
  if (sendAt.value === '') {
    return 'Tarih ve saat seçin.'
  }
  if (sendAt.value < earliest) {
    return `${tooSoon(sendAt.value)} En erken ${formatWall(earliest)} seçilebilir.`
  }
  if (sendAt.value > latest) {
    return `Bu zaman 7 günden ileride. En geç ${formatWall(latest)} seçilebilir.`
  }
  return ''
})

/** Which of the two a time before the earliest is: already past, or too close (U4). */
function tooSoon(wall: WallTime): string {
  return wall <= wallTime(clock.value + skew, zone.value)
    ? 'Bu zaman geçti.'
    : 'Bu zamana 5 dakikadan az kaldı.'
}

const sendAtHint = computed(
  () =>
    `${capital(zoneName(zone.value))} ile, şu andan en az 5\u00a0dakika, en çok 7\u00a0gün sonrası seçilebilir.`,
)

/** The approval counted again: its counts replace the ones on screen, which stay beside. */
function recount(d: Record<string, unknown>) {
  const frozen = (d.frozen_counts ?? {}) as ChannelCounts
  previous.value = { ...(previous.value ?? counts.value) }
  counts.value = { ...counts.value, ...frozen }
  if (typeof d.counted_at === 'string') {
    countedAt.value = d.counted_at
  }
  recounted.value = true
}

/** Why a message no longer fits, for the edit that opens: the name, the length, the cut. */
function tooLong(details: Record<string, unknown>): { channel: Channel; notice: string } {
  const errors = Array.isArray(details.errors) ? (details.errors as { field: string }[]) : []
  const field = (errors[0]?.field ?? 'sms.body') as ContentField
  const lengths = (details.lengths ?? {}) as Record<string, number>
  const length = lengths[field]
  const what =
    field === 'sms.body' ? 'SMS' : field === 'email.subject' ? 'E-posta konusu' : 'E-posta metni'
  // The instruction names what to shorten, so no sentence starts with a number (the
  // ux-reviewer's U2, 11b). The notice is a banner's title, a plain string, so a no-break
  // space keeps each count with its word (ui-taste, round 2's N1).
  const shorten = field === 'email.subject' ? 'Konuyu' : 'Metni'
  const cut =
    length !== undefined && length > LIMITS[field]
      ? ` ${what} bu isimle ${number.format(length)}\u00a0karakter oluyor, sınır ${number.format(LIMITS[field])}. ${shorten} ${number.format(length - LIMITS[field])}\u00a0karakter kısaltın.`
      : ` ${what} bu isimle sınırı aşıyor. ${shorten} kısaltın.`
  return {
    channel: field === 'sms.body' ? 'sms' : 'email',
    notice: `Onay anında kitlede daha uzun bir isim çıktı. ${nothing}${cut}`,
  }
}

/**
 * Why the server refused the time, with the bound it missed as of the approval: which
 * is later than the refused time, since that is why it was refused (U1).
 */
function refusedTime(code: string, refused: WallTime, details: Record<string, unknown>): string {
  const bound = code === 'send_at_too_soon' ? details.earliest : details.latest
  const at = typeof bound === 'string' ? formatWall(wallOf(bound)) : ''
  if (code === 'send_at_too_soon') {
    const why = `${tooSoon(refused)} ${nothing}`
    return at ? `${why} En erken ${at} seçilebilir.` : why
  }
  const why = `Bu zaman 7 günden ileride. ${nothing}`
  return at ? `${why} En geç ${at} seçilebilir.` : why
}

/** The wall time of an RFC 3339 time the server gave in the display zone. */
const wallOf = (at: string): WallTime => at.slice(0, 16)

/** Which message another tab changed, by name (the reviewer's U15). */
function changedTitle(before: ContentCopy | null | undefined, after: ContentCopy): string {
  const sms = before?.sms.body !== after.sms.body
  const email =
    before?.email.subject !== after.email.subject || before?.email.body !== after.email.body
  if (sms && !email) {
    return 'SMS bu sırada başka bir yerde değişti.'
  }
  if (email && !sms) {
    return 'E-posta bu sırada başka bir yerde değişti.'
  }
  return 'Mesajlar bu sırada başka bir yerde değişti.'
}

async function doApprove() {
  banner.value = null
  changed.value = false
  const seen: ChannelCounts = {}
  for (const ch of selected.value) {
    seen[ch] = counts.value[ch] ?? 0
  }
  approving.value = true
  try {
    const answer = await approve(
      campaign.id,
      hash.value,
      selected.value,
      seen,
      when.value === 'later' ? sendAt.value : undefined,
    )
    approval.value = answer.approval
    emit('approved', answer)
    // The links are the campaign's own now, and the name the frozen audience's.
    view.value = await getContent(campaign.id).catch(() => view.value)
  } catch (e) {
    if (!(e instanceof ApiError)) {
      throw e
    }
    const d = e.details
    switch (e.code) {
      case 'audience_changed':
        recount(d)
        changed.value = true
        break
      case 'content_changed': {
        const current = d.campaign as Campaign | undefined
        let title = 'Mesajlar bu sırada başka bir yerde değişti.'
        if (current?.content && view.value) {
          title = changedTitle(view.value.content, current.content)
          view.value = {
            ...view.value,
            content: current.content,
            content_hash: current.content_hash,
          }
        }
        banner.value = {
          tone: 'info',
          title,
          text: `${nothing} Güncel hâlini aşağıda okuyup yeniden onaylayın.`,
        }
        break
      }
      case 'send_at_too_soon':
      case 'send_at_too_late':
        // The time passed while the step was open: the field says which times it takes.
        sendAtRefused.value = refusedTime(e.code, sendAt.value, d)
        break
      case 'campaign_approved':
      case 'campaign_cancelled':
      case 'audience_required':
      case 'audience_blocked':
      case 'content_required':
        // Another tab changed the campaign: the page shows it as it is now (FR-APR-03).
        emit('reload')
        break
      case 'content_too_long':
        emit('editMessage', tooLong(d))
        break
      case 'empty_audience': {
        recount(d)
        const elsewhere = CHANNELS.some(
          (ch) => !selected.value.includes(ch) && (counts.value[ch] ?? 0) > 0,
        )
        banner.value = {
          tone: 'danger',
          title: 'Seçili kanallarda gönderilecek kimse kalmadı.',
          text: `${nothing} ${elsewhere ? "Başka bir kanal seçin ya da brief'i değiştirin." : "Brief'i değiştirip kitleyi yeniden çıkarın."}`,
        }
        break
      }
      default:
        banner.value = { tone: 'danger', title: e.message, text: nothing }
    }
  } finally {
    approving.value = false
  }
}

// What "Onayla" does, with the numbers (the reviewer's U4), and what the SMS costs before
// it is given (the user's decisions, 2026-11-30 and 2026-12-01): the people times the
// longest name's parts, said as an estimate counted on that name (FR-CNT-10). A shorter
// name with Turkish letters can take one more part, so it is no bound; the exact count
// is made per message at send, and the dashboard shows it (S5).
const smsSentence = computed(() => {
  const people = counts.value.sms ?? 0
  const rc = view.value?.render_context
  const each = texts.value && rc ? smsCost(texts.value['sms.body'], rc).parts : 1
  const whose = rc && rc.longest_name !== '' ? 'en uzun isimle kişi başı' : 'kişi başı'
  return `${number.format(people)} kişiye SMS (${whose} ${number.format(each)}, yaklaşık ${number.format(people * each)} SMS)`
})

const outcome = computed(() => {
  const parts = selected.value.map((ch) =>
    ch === 'sms'
      ? smsSentence.value
      : `${number.format(counts.value.email ?? 0)} kişiye birer e-posta`,
  )
  if (when.value === 'later') {
    // The user's wording (2026-12-02): the time leads, then who gets what (the SMS
    // estimate kept, FR-CNT-10), what waiting means for the audience (D-07, D-29), and
    // that nothing changes but a cancel stays open. That a cancel cannot be undone is
    // said in the cancel's own question.
    const who = selected.value.map((ch) =>
      ch === 'sms' ? smsSentence.value : `${number.format(counts.value.email ?? 0)} kişiye e-posta`,
    )
    return `Gönderim ${formatWallAt(sendAt.value)} (${zoneName(zone.value)}) başlar, ${who.join(' ve ')} gider. Kitle şimdi belirlenir, o zamana kadar yalnızca izni geri alanlar çıkarılır. Onaydan sonra hiçbir şey değiştirilemez, ama gönderim başlayana kadar iptal edebilirsiniz.`
  }
  return `Onaylarsanız ${parts.join(' ve ')} gönderilmek üzere sıraya alınır. Sonra brief, kitle ve mesajlar değiştirilemez.`
})

// "Onayla" opens only with someone to send to, and a time it can take, and says why
// when it does not; what is wrong with the time is said under its field.
const locked = computed(() => {
  if (selected.value.length === 0) {
    return 'En az bir kanal seçin.'
  }
  if (selected.value.every((ch) => (counts.value[ch] ?? 0) === 0)) {
    return 'Seçili kanallarda gönderilecek kimse yok.'
  }
  if (sendAtError.value) {
    return 'Önce gönderim zamanını düzeltin.'
  }
  return ''
})

const approvedChannels = computed(() => approval.value?.channels ?? [])
</script>

<template>
  <div class="approval-panel">
    <UiBanner v-if="loadError" tone="danger" :title="loadError">
      <p><UiButton variant="link" @click="load">Yeniden dene</UiButton></p>
    </UiBanner>

    <!-- Loading keeps the final layout: the headings are known, the rest waits. -->
    <template v-else-if="loading">
      <UiSection title="Kanallar">
        <UiSkeleton label="Onay adımı yükleniyor" :lines="2" />
      </UiSection>
      <UiSection title="Gidecek mesajlar">
        <div class="approval-messages-skeleton">
          <UiSkeleton box :lines="3" />
          <UiSkeleton box :lines="6" />
        </div>
      </UiSection>
    </template>

    <!-- Approved: the step is the send now. How far it has come leads (FR-SND-09), then
         what went into the queue, as it was frozen. -->
    <template v-else-if="approval">
      <SendDashboard
        :campaign-id="campaign.id"
        :frozen="approval.frozen_counts"
        :channels="approval.channels"
      />
      <ApprovalSummary
        mode="approved"
        :channels="approval.channels"
        :counts="approval.frozen_counts"
        :previous="approval.preview_counts"
        :counted-at="approval.approved_at"
        :zone="approval.zone"
      />
      <UiSection title="Onaylanan mesajlar">
        <template v-if="texts && view" #meta>
          <ContentOrigin :edited="campaign.content_edited" />
        </template>
        <ContentMessages
          v-if="texts && view"
          :texts="texts"
          :render-context="view.render_context"
          mode="checked"
          :level="3"
          links-final
          approved
          :channels="approvedChannels"
        />
      </UiSection>
    </template>

    <template v-else-if="view && texts">
      <UiSection title="Kanallar">
        <ApprovalSummary
          v-model:selected="selected"
          mode="select"
          :counts="counts"
          :previous="previous"
          :counted-at="countedAt"
          :zone="zone"
          :recounted="recounted"
          :from-brief="fromBrief"
          :changed="changed"
          :approving="approving"
          @approve-again="doApprove"
          @cancel="changed = false"
        />
      </UiSection>

      <UiBanner v-if="banner" :tone="banner.tone" :title="banner.title">
        <p>{{ banner.text }}</p>
      </UiBanner>

      <UiSection title="Gidecek mesajlar">
        <template v-if="selected.length > 0" #meta>
          <ContentOrigin :edited="campaign.content_edited" />
        </template>
        <ContentMessages
          v-if="selected.length > 0"
          :texts="texts"
          :render-context="view.render_context"
          mode="checked"
          :level="3"
          :channels="selected"
        />
        <p v-else class="t-body t-muted">Kanal seçilmedi.</p>
      </UiSection>

      <!-- When the send starts (B-1): "Hemen" leaves the approval as it always was. -->
      <UiSection title="Ne zaman gönderilsin?">
        <div class="approval-when">
          <UiRadioGroup v-model="when" legend="Ne zaman gönderilsin?" :options="WHEN_OPTIONS" />
          <div v-if="when === 'later'" class="approval-when-field">
            <UiField
              v-model="sendAt"
              type="datetime-local"
              label="Gönderim zamanı"
              :min="window_.earliest"
              :max="window_.latest"
              :error="sendAtError"
              :hint="sendAtHint"
            />
          </div>
        </div>
      </UiSection>

      <div v-if="!changed" class="approval-actions-block">
        <!-- A count stays with its word, and "e-posta" is never broken (ui-taste U12). -->
        <p v-if="!locked" class="t-body approval-note">
          <span v-for="(p, i) in pieces(outcome)" :key="i" :class="{ 'approval-keep': p.keep }">{{
            p.text
          }}</span>
        </p>
        <div class="approval-actions">
          <UiButton variant="primary" :disabled="locked !== '' || approving" @click="doApprove">{{
            approving ? 'Onaylanıyor…' : 'Onayla'
          }}</UiButton>
          <UiButton :disabled="approving" @click="emit('back')">Mesajlara dön</UiButton>
        </div>
        <p v-if="locked" class="t-sm t-muted">{{ locked }}</p>
      </div>
    </template>
  </div>
</template>

<style scoped>
/* The parts of the step (the channels, the messages, the approval) hold groups of their
   own, such as the SMS and the email, which are --space-8 apart; so the parts are
   --space-12 apart, or they would read as siblings of those groups (ui-taste spacing
   table; the ux-reviewer's U2, 07b). */
.approval-panel {
  display: grid;
  gap: var(--space-12);
}

.approval-messages-skeleton {
  display: grid;
  gap: var(--space-8);
}

/* A count and its word, and "e-posta", stay on one line (U12). */
.approval-keep {
  white-space: nowrap;
}

.approval-note {
  max-width: var(--measure);
}

/* The choice and its field are one group; the field's error and hint take the
   column's measure, its control only the width of a date and time (U4). */
.approval-when {
  display: grid;
  gap: var(--space-6);
  justify-items: start;
}

.approval-when-field {
  width: 100%;
  max-width: var(--measure);
}

.approval-actions-block {
  display: grid;
  gap: var(--space-3);
}

.approval-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
}
</style>
