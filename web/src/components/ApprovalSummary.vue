<script setup lang="ts">
// The counts of an approval, the frozen audience against the count the marketer saw
// (FR-APR-05, D-07), in two moments:
// - changed: the approval found more people than the marketer saw for a channel, so
//   nothing was approved; both counts are shown and the marketer is asked again;
// - approved: the frozen counts that went into the send queue, with the count seen
//   before when the two differ (it can narrow: someone left the rule or revoked consent).
import { computed } from 'vue'
import type { Channel, ChannelCounts } from '../api/campaigns'
import UiBanner from './ui/UiBanner.vue'
import UiButton from './ui/UiButton.vue'
import UiFigure from './ui/UiFigure.vue'
import UiStatus from './ui/UiStatus.vue'

const {
  mode,
  channels,
  preview,
  frozen,
  approvedAt = '',
  zone = '',
  approving = false,
} = defineProps<{
  mode: 'changed' | 'approved'
  channels: readonly Channel[]
  /** The counts the marketer saw. */
  preview: ChannelCounts
  /** The counts the approval froze, or found. */
  frozen: ChannelCounts
  /** RFC 3339 in the display zone, once approved. */
  approvedAt?: string
  zone?: string
  approving?: boolean
}>()
const emit = defineEmits<{ approveAgain: []; cancel: [] }>()

const NAMES: Record<Channel, string> = { sms: 'SMS', email: 'E-posta' }
const number = new Intl.NumberFormat('tr-TR')

const rows = computed(() =>
  channels.map((ch) => {
    const seen = preview[ch] ?? 0
    const now = frozen[ch] ?? 0
    let note = ''
    if (seen !== now) {
      note =
        mode === 'changed'
          ? `Gördüğünüz: ${number.format(seen)} kişi.`
          : `Önizlemede ${number.format(seen)} kişiydi; onay anında yeniden sayıldı.`
    }
    return { ch, name: NAMES[ch], value: number.format(now), note }
  }),
)

const when = computed(() =>
  approvedAt
    ? new Intl.DateTimeFormat('tr-TR', {
        dateStyle: 'long',
        timeStyle: 'short',
        timeZone: zone || undefined,
      }).format(new Date(approvedAt))
    : '',
)
</script>

<template>
  <div class="approval-summary">
    <UiBanner
      v-if="mode === 'changed'"
      tone="warning"
      title="Kitle onay anında yeniden sayıldı ve büyüdü."
    >
      <p>Hiçbir şey onaylanmadı. Yeni sayılarla onaylamak istiyor musunuz?</p>
    </UiBanner>
    <div v-else class="approval-summary-status">
      <UiStatus tone="success">Onaylandı</UiStatus>
      <span class="t-sm t-muted t-num">{{ when }}</span>
    </div>

    <dl class="approval-summary-counts">
      <UiFigure v-for="r in rows" :key="r.ch" :label="r.name" :value="r.value" unit="kişi">
        <template v-if="r.note" #default>{{ r.note }}</template>
      </UiFigure>
    </dl>

    <div v-if="mode === 'changed'" class="approval-summary-actions">
      <UiButton variant="primary" :disabled="approving" @click="emit('approveAgain')">
        {{ approving ? 'Onaylanıyor…' : 'Yeni sayılarla onayla' }}
      </UiButton>
      <UiButton :disabled="approving" @click="emit('cancel')">Vazgeç</UiButton>
    </div>
  </div>
</template>

<style scoped>
.approval-summary {
  display: grid;
  gap: var(--space-3);
  max-width: var(--measure);
}

.approval-summary-status {
  align-items: baseline;
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1) var(--space-3);
}

.approval-summary-counts {
  display: grid;
  margin: 0;
}

.approval-summary-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
}
</style>
