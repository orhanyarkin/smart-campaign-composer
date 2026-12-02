<script setup lang="ts">
// The counts of the approval step, in one place (FR-APR-05, D-07; the reviewer's U1 and
// U3: the counts are never printed twice, and never change without a word):
// - select: the channels to approve, each with its count and a box to tick (FR-AUD-10),
//   and when the counts were made. After the approval counted again (a 409 or 422), each
//   changed row keeps the count the marketer saw beside the new one, the time line says
//   so, and when the audience grew the marketer is asked again;
// - approved: the time of the approval, and for a channel whose count the approval made
//   again, both counts (it can narrow: someone left the rule or revoked consent). The
//   frozen counts themselves are in the send's lines above it (SendDashboard).
import { computed } from 'vue'
import { CHANNELS, type Channel, type ChannelCounts } from '../api/campaigns'
import UiBanner from './ui/UiBanner.vue'
import UiButton from './ui/UiButton.vue'
import UiCheckbox from './ui/UiCheckbox.vue'
import UiStatus from './ui/UiStatus.vue'

const {
  mode,
  counts,
  previous = null,
  channels = CHANNELS,
  countedAt = '',
  zone = '',
  recounted = false,
  fromBrief = false,
  changed = false,
  approving = false,
} = defineProps<{
  mode: 'select' | 'approved'
  /** The counts now: made when the step opened, made again by the approval, or frozen. */
  counts: ChannelCounts
  /** The counts the marketer saw before the approval counted again. */
  previous?: ChannelCounts | null
  /** The rows of the approved view: the approved channels. */
  channels?: readonly Channel[]
  /** RFC 3339 in the display zone. */
  countedAt?: string
  zone?: string
  /** The counts were made again by the approval. */
  recounted?: boolean
  /** The channels came selected from the brief. */
  fromBrief?: boolean
  /** The approval found more people than the marketer saw: ask again. */
  changed?: boolean
  approving?: boolean
}>()
const selected = defineModel<Channel[]>('selected', { default: () => [] })
const emit = defineEmits<{ approveAgain: []; cancel: [] }>()

const NAMES: Record<Channel, string> = { sms: 'SMS', email: 'E-posta' }
const number = new Intl.NumberFormat('tr-TR')

function seenBefore(ch: Channel): string {
  const before = previous?.[ch]
  return before === undefined || before === counts[ch]
    ? ''
    : `Gördüğünüz: ${number.format(before)} kişi.`
}

// Approved, the counts are the send's, beside what went out (SendDashboard; the user's
// decision on the ux-reviewer's U2, 2026-12-01). The record keeps its time, and both
// counts of a channel the approval counted again (FR-APR-05).
const recountedLines = computed(() =>
  channels.flatMap((ch) => {
    const before = previous?.[ch]
    const now = counts[ch]
    return before === undefined || now === undefined || before === now
      ? []
      : [
          `${NAMES[ch]}: gördüğünüz ${number.format(before)} kişi, onay anında ${number.format(now)} kişi olarak yeniden sayıldı.`,
        ]
  }),
)

const rows = computed(() =>
  (mode === 'select' ? CHANNELS : channels).map((ch) => ({
    ch,
    name: NAMES[ch],
    value: number.format(counts[ch] ?? 0),
    note: seenBefore(ch),
  })),
)

function toggle(ch: Channel, on: boolean) {
  selected.value = CHANNELS.filter((c) => (c === ch ? on : selected.value.includes(c)))
}

const time = computed(() =>
  countedAt
    ? new Intl.DateTimeFormat('tr-TR', { timeStyle: 'short', timeZone: zone || undefined }).format(
        new Date(countedAt),
      )
    : '',
)

const countedLine = computed(() => {
  if (recounted) {
    return `${time.value} itibarıyla, onay anında yeniden sayıldı.`
  }
  const brief = fromBrief ? "Brief'te istenen kanallar seçili geldi. " : ''
  const counted = time.value
    ? `${time.value} itibarıyla sayıldı ve onaylarken yeniden sayılır.`
    : 'Onaylarken yeniden sayılır.'
  return `${brief}${counted}`
})

const approvedAt = computed(() =>
  countedAt
    ? new Intl.DateTimeFormat('tr-TR', {
        dateStyle: 'long',
        timeStyle: 'short',
        timeZone: zone || undefined,
      }).format(new Date(countedAt))
    : '',
)
</script>

<template>
  <div class="approval-summary">
    <template v-if="mode === 'select'">
      <div class="approval-summary-rows">
        <UiCheckbox
          v-for="r in rows"
          :key="r.ch"
          :model-value="selected.includes(r.ch)"
          :label="r.name"
          @update:model-value="toggle(r.ch, $event)"
        >
          <template #meta>
            <span class="t-num approval-summary-count">{{ r.value }}</span>
            <span class="t-sm t-muted"> kişi</span>
          </template>
          <template v-if="r.note" #note>{{ r.note }}</template>
        </UiCheckbox>
      </div>
      <p class="t-sm t-muted approval-summary-time">{{ countedLine }}</p>

      <template v-if="changed">
        <UiBanner tone="warning" title="Kitle onay anında yeniden sayıldı ve büyüdü.">
          <p>Hiçbir şey onaylanmadı. Yeni sayılarla onaylamak istiyor musunuz?</p>
        </UiBanner>
        <div class="approval-summary-actions">
          <UiButton variant="primary" :disabled="approving" @click="emit('approveAgain')">
            {{ approving ? 'Onaylanıyor…' : 'Yeni sayılarla onayla' }}
          </UiButton>
          <UiButton :disabled="approving" @click="emit('cancel')">Vazgeç</UiButton>
        </div>
      </template>
    </template>

    <template v-else>
      <div class="approval-summary-status">
        <UiStatus tone="success">Onaylandı</UiStatus>
        <span class="t-sm t-muted t-num">{{ approvedAt }}</span>
      </div>
      <p
        v-for="line in recountedLines"
        :key="line"
        class="t-sm t-muted t-num approval-summary-time"
      >
        {{ line }}
      </p>
    </template>
  </div>
</template>

<style scoped>
.approval-summary {
  display: grid;
  gap: var(--space-3);
  max-width: var(--measure);
}

.approval-summary-rows,
.approval-summary-figures {
  display: grid;
  margin: 0;
}

.approval-summary-count {
  font-size: var(--font-size-figure);
}

.approval-summary-time {
  max-width: var(--measure);
}

.approval-summary-status {
  align-items: baseline;
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1) var(--space-3);
}

.approval-summary-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
}
</style>
