<script setup lang="ts">
// The approval step (SPEC §4.1 step 5, FR-APR). The marketer picks the channels, each
// with its count made again when the step opens, reads the messages that will go out,
// and approves. The approval counts the audience again at that moment and freezes it
// (D-07), so the step says what happens next to the button: after it, the brief, the
// audience and the messages cannot change.
//
// What can come back instead of an approval, each with nothing approved:
// - the audience grew: both counts, and the question again (ApprovalSummary);
// - the messages changed elsewhere: the current ones, to read and approve again;
// - a longer name entered the audience and a message no longer fits: the message's edit
//   opens in the messages step, saying why (the user's decision 3A);
// - nobody in the selected channels.
// Once approved, the step shows the frozen counts, the time and the approved messages
// with their real links; nothing is counted live again.
import { computed, shallowRef, watch } from 'vue'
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
  type Preview,
} from '../api/campaigns'
import { LIMITS } from '../composables/useLimits'
import ApprovalSummary from './ApprovalSummary.vue'
import ContentMessages from './ContentMessages.vue'
import UiBanner from './ui/UiBanner.vue'
import UiButton from './ui/UiButton.vue'
import UiCheckbox from './ui/UiCheckbox.vue'
import UiSection from './ui/UiSection.vue'
import UiSkeleton from './ui/UiSkeleton.vue'

const { campaign } = defineProps<{ campaign: Campaign }>()
const emit = defineEmits<{
  approved: [answer: ApproveAnswer]
  /** A message no longer fits the frozen audience: open its edit, saying why. */
  editMessage: [open: { channel: Channel; notice: string }]
  back: []
  reload: []
}>()

const NAMES: Record<Channel, string> = { sms: 'SMS', email: 'E-posta' }
const number = new Intl.NumberFormat('tr-TR')

const loading = shallowRef(true)
const loadError = shallowRef('')
const audience = shallowRef<Preview | null>(null)
const view = shallowRef<ContentView | null>(null)
const approval = shallowRef<Approval | null>(null)

// The channels the brief asked for come selected; a brief that named none gets both
// (FR-AUD-10). The marketer can change them.
const requested = campaign.requested_channels.filter((c): c is Channel =>
  (CHANNELS as readonly string[]).includes(c),
)
const selected = shallowRef<Channel[]>(requested.length > 0 ? [...requested] : [...CHANNELS])
const fromBrief = requested.length > 0

// The counts the marketer has seen, per channel; after "audience_changed" the new ones.
const seen = shallowRef<ChannelCounts>({})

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
      audience.value = p
      view.value = v
      seen.value = { sms: p.counts?.sms ?? 0, email: p.counts?.email ?? 0 }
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

function toggle(ch: Channel, on: boolean) {
  outcome.value = null
  selected.value = CHANNELS.filter((c) => (c === ch ? on : selected.value.includes(c)))
}

const countedAt = computed(() => {
  const p = audience.value
  if (!p?.as_of) {
    return ''
  }
  return new Intl.DateTimeFormat('tr-TR', { timeStyle: 'short', timeZone: p.zone }).format(
    new Date(p.as_of),
  )
})

const texts = computed<Record<ContentField, string> | null>(() => {
  const c: ContentCopy | null | undefined = approval.value?.content ?? view.value?.content
  return c
    ? { 'sms.body': c.sms.body, 'email.subject': c.email.subject, 'email.body': c.email.body }
    : null
})
const hash = computed(() => view.value?.content_hash ?? '')

type Outcome =
  | { kind: 'changed'; preview: ChannelCounts; frozen: ChannelCounts }
  | { kind: 'banner'; tone: 'info' | 'danger'; title: string; text: string }
const outcome = shallowRef<Outcome | null>(null)
const approving = shallowRef(false)

const nothing = 'Hiçbir şey onaylanmadı.'

/** Why a message no longer fits, for the edit that opens: the name, the length, the cut. */
function tooLong(details: Record<string, unknown>): { channel: Channel; notice: string } {
  const errors = Array.isArray(details.errors) ? (details.errors as { field: string }[]) : []
  const field = (errors[0]?.field ?? 'sms.body') as ContentField
  const lengths = (details.lengths ?? {}) as Record<string, number>
  const length = lengths[field]
  const what =
    field === 'sms.body' ? 'SMS' : field === 'email.subject' ? 'E-posta konusu' : 'E-posta metni'
  const cut =
    length !== undefined && length > LIMITS[field]
      ? ` ${what} bu isimle ${number.format(length)} karakter oluyor; ${number.format(length - LIMITS[field])} karakter kısaltın.`
      : ` ${what} bu isimle sınırı aşıyor; kısaltın.`
  return {
    channel: field === 'sms.body' ? 'sms' : 'email',
    notice: `Onay anında kitlede daha uzun bir isim çıktı. ${nothing}${cut}`,
  }
}

async function doApprove() {
  outcome.value = null
  const counts: ChannelCounts = {}
  for (const ch of selected.value) {
    counts[ch] = seen.value[ch] ?? 0
  }
  approving.value = true
  try {
    const answer = await approve(campaign.id, hash.value, selected.value, counts)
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
      case 'audience_changed': {
        const frozen = (d.frozen_counts ?? {}) as ChannelCounts
        outcome.value = {
          kind: 'changed',
          preview: (d.preview_counts ?? {}) as ChannelCounts,
          frozen,
        }
        // The marketer has seen the new counts now.
        seen.value = { ...seen.value, ...frozen }
        break
      }
      case 'content_changed': {
        const current = d.campaign as Campaign | undefined
        if (current?.content && view.value) {
          view.value = {
            ...view.value,
            content: current.content,
            content_hash: current.content_hash,
          }
        }
        outcome.value = {
          kind: 'banner',
          tone: 'info',
          title: 'Mesajlar bu sırada başka bir yerde değişti.',
          text: `${nothing} Güncel mesajlar aşağıda; okuyup yeniden onaylayın.`,
        }
        break
      }
      case 'campaign_approved':
        emit('reload')
        break
      case 'content_too_long':
        emit('editMessage', tooLong(d))
        break
      case 'empty_audience':
        outcome.value = {
          kind: 'banner',
          tone: 'danger',
          title: 'Seçili kanallarda gönderilecek kimse yok.',
          text: `${nothing} Başka bir kanal seçin ya da brief'i değiştirin.`,
        }
        break
      default:
        outcome.value = { kind: 'banner', tone: 'danger', title: e.message, text: nothing }
    }
  } finally {
    approving.value = false
  }
}

const approvedChannels = computed(() => approval.value?.channels ?? [])
</script>

<template>
  <div class="approval-panel">
    <UiBanner v-if="loadError" tone="danger" :title="loadError">
      <p><UiButton variant="link" @click="load">Yeniden dene</UiButton></p>
    </UiBanner>

    <template v-else-if="loading">
      <UiSkeleton label="Onay adımı yükleniyor" :lines="3" />
      <UiSkeleton box />
      <UiSkeleton box />
    </template>

    <!-- Approved: what went into the queue, as it was frozen. -->
    <template v-else-if="approval">
      <ApprovalSummary
        mode="approved"
        :channels="approval.channels"
        :preview="approval.preview_counts"
        :frozen="approval.frozen_counts"
        :approved-at="approval.approved_at"
        :zone="approval.zone"
      />
      <p class="t-body approval-note">
        Gönderim adımı henüz hazır değil. Mesajlar gönderim sırasında bekliyor; hiçbir şey
        gönderilmedi.
      </p>
      <UiSection title="Onaylanan mesajlar">
        <ContentMessages
          v-if="texts && view"
          :texts="texts"
          :render-context="view.render_context"
          mode="checked"
          :edited="campaign.content_edited"
          :channels="approvedChannels"
        />
      </UiSection>
    </template>

    <template v-else-if="audience && view && texts">
      <UiSection title="Kanallar">
        <div class="approval-channels">
          <UiCheckbox
            v-for="ch in CHANNELS"
            :key="ch"
            :model-value="selected.includes(ch)"
            :label="NAMES[ch]"
            @update:model-value="toggle(ch, $event)"
          >
            <template #meta>
              <span class="t-num approval-count">{{ number.format(seen[ch] ?? 0) }}</span>
              <span class="t-sm t-muted"> kişi</span>
            </template>
          </UiCheckbox>
        </div>
        <p class="t-sm t-muted approval-note">
          {{ fromBrief ? "Brief'te istenen kanallar seçili geldi. " : ''
          }}{{ countedAt ? `${countedAt} itibarıyla sayıldı; ` : '' }}onaylarken yeniden sayılır.
        </p>
      </UiSection>

      <ApprovalSummary
        v-if="outcome?.kind === 'changed'"
        mode="changed"
        :channels="selected"
        :preview="outcome.preview"
        :frozen="outcome.frozen"
        :approving="approving"
        @approve-again="doApprove"
        @cancel="outcome = null"
      />
      <UiBanner v-else-if="outcome?.kind === 'banner'" :tone="outcome.tone" :title="outcome.title">
        <p>{{ outcome.text }}</p>
      </UiBanner>

      <UiSection title="Gidecek mesajlar">
        <ContentMessages
          v-if="selected.length > 0"
          :texts="texts"
          :render-context="view.render_context"
          mode="checked"
          :edited="campaign.content_edited"
          :channels="selected"
        />
        <p v-else class="t-body t-muted">Kanal seçilmedi.</p>
      </UiSection>

      <div v-if="outcome?.kind !== 'changed'" class="approval-actions-block">
        <div class="approval-actions">
          <UiButton
            variant="primary"
            :disabled="selected.length === 0 || approving"
            @click="doApprove"
            >{{ approving ? 'Onaylanıyor…' : 'Onayla' }}</UiButton
          >
          <UiButton :disabled="approving" @click="emit('back')">Mesajlara dön</UiButton>
        </div>
        <p v-if="selected.length === 0" class="t-sm t-muted">En az bir kanal seçin.</p>
        <p v-else class="t-sm t-muted approval-note">
          Onaylarsanız kitle şu anki haliyle dondurulur ve mesajlar gönderim sırasına alınır. Sonra
          brief, kitle ve mesajlar değiştirilemez.
        </p>
      </div>
    </template>
  </div>
</template>

<style scoped>
.approval-panel {
  display: grid;
  gap: var(--space-8);
}

.approval-channels {
  display: grid;
  max-width: var(--measure);
}

.approval-count {
  font-size: var(--font-size-figure);
}

.approval-note {
  max-width: var(--measure);
}

.approval-actions-block {
  display: grid;
  gap: var(--space-2);
}

.approval-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
}
</style>
