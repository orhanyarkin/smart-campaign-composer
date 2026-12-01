<script setup lang="ts">
// The audience step (SPEC §4.1 step 2). "Kitleyi çıkar" asks Claude for a rule, which the
// backend validates and counts. The panel shows, in this order: the rule as one plain
// Turkish sentence, the conditions to check one by one, then the count per channel at a
// moderate size with when it was counted (Tezgah). The time window and the attempt the
// rule needed are kept, as secondary information, under "Ayrıntılar" (ui-taste "Primary
// and secondary information"). While Claude works it shows the elapsed time and the
// limit in words, and "İptal", which aborts the request and with it the LLM call
// (FR-AUD-11). A brief the whitelist cannot fully express is blocked with what was not
// understood and the criteria that can be used (FR-AUD-05). A campaign that already has
// a rule shows it again on load, counted anew without the LLM, so a reload keeps the
// result.
//
// Screen readers hear one short sentence per state change, from a visually hidden live
// region: never the timer, which changes every second, and never a banner, which is an
// alert of its own (NFR-A11Y-01).
import { computed, onScopeDispose, shallowRef } from 'vue'
import {
  ApiError,
  generateAudience,
  showAudience,
  type Campaign,
  type Preview,
} from '../api/campaigns'
import { formatElapsed, formatLimit, useElapsed } from '../composables/useElapsed'
import UiBanner from './ui/UiBanner.vue'
import UiButton from './ui/UiButton.vue'
import UiSkeleton from './ui/UiSkeleton.vue'
import UiDetails from './ui/UiDetails.vue'
import UiFigure from './ui/UiFigure.vue'
import UiStatus from './ui/UiStatus.vue'

const {
  campaignId,
  stageSeconds,
  hasRule = false,
  hasContent = false,
} = defineProps<{
  campaignId: string
  stageSeconds: number
  hasRule?: boolean
  /** The campaign has saved messages, which a new audience clears (A-26). */
  hasContent?: boolean
}>()
const emit = defineEmits<{ updated: [campaign: Campaign]; editBrief: []; next: [] }>()

type State =
  | { kind: 'idle'; note?: string }
  | { kind: 'loading' }
  | { kind: 'running' }
  | { kind: 'ready'; preview: Preview }
  | { kind: 'blocked'; preview: Preview }
  | { kind: 'failed'; message: string; rejected?: boolean }

const state = shallowRef<State>({ kind: hasRule ? 'loading' : 'idle' })
const elapsed = useElapsed()
let inFlight: AbortController | undefined

function settle(preview: Preview) {
  state.value = preview.blocked ? { kind: 'blocked', preview } : { kind: 'ready', preview }
}

async function loadStored() {
  const request = new AbortController()
  inFlight = request
  try {
    settle(await showAudience(campaignId, request.signal))
  } catch {
    if (!request.signal.aborted) {
      state.value = { kind: 'idle' }
    }
  } finally {
    if (inFlight === request) {
      inFlight = undefined
    }
  }
}

if (hasRule) {
  void loadStored()
}

async function run() {
  inFlight?.abort()
  const request = new AbortController()
  inFlight = request
  state.value = { kind: 'running' }
  elapsed.start()
  try {
    const preview = await generateAudience(campaignId, request.signal)
    settle(preview)
    emit('updated', preview.campaign)
  } catch (error) {
    if (request.signal.aborted) {
      state.value = { kind: 'idle', note: 'Durduruldu. Kampanya olduğu gibi kaldı.' }
    } else {
      state.value =
        error instanceof ApiError && error.code === 'llm_rejected'
          ? // A retry gets the same answer until the settings are fixed (B1); the brief
            // is fine, so the marketer should not edit it (the user's words).
            {
              kind: 'failed',
              message: "Yapay zekâ ayarlarında bir sorun var, brief'iniz sorunsuz.",
              rejected: true,
            }
          : {
              kind: 'failed',
              message: error instanceof ApiError ? error.message : 'Beklenmeyen bir hata oluştu.',
            }
    }
  } finally {
    elapsed.stop()
    if (inFlight === request) {
      inFlight = undefined
    }
  }
}

function cancel() {
  inFlight?.abort()
}

onScopeDispose(cancel)

const counts = new Intl.NumberFormat('tr-TR')

function dateTime(iso: string, zone: string) {
  return new Intl.DateTimeFormat('tr-TR', {
    dateStyle: 'long',
    timeStyle: 'short',
    timeZone: zone,
  }).format(new Date(iso))
}

const progress = computed(
  () => `${formatElapsed(elapsed.seconds.value)} · en fazla ${formatLimit(stageSeconds)}`,
)

// What the live region says. Blocked and failed are left to their banners, which are
// alerts and are read at once.
const announcement = computed(() => {
  const s = state.value
  switch (s.kind) {
    case 'running':
      return 'Kitle çıkarılıyor.'
    case 'ready':
      return s.preview.counts
        ? `Kitle hazır: SMS ${counts.format(s.preview.counts.sms)} kişi, e-posta ${counts.format(s.preview.counts.email)} kişi.`
        : ''
    case 'idle':
      return s.note ?? ''
    default:
      return ''
  }
})

/** "meslek" -> "Meslek": the criteria are list items, labels that start with a capital. */
function capitalize(text: string) {
  return text.charAt(0).toLocaleUpperCase('tr-TR') + text.slice(1)
}
</script>

<template>
  <div class="audience-panel">
    <p class="visually-hidden" aria-live="polite">{{ announcement }}</p>
    <div class="audience-live">
      <template v-if="state.kind === 'idle'">
        <p class="t-body t-muted audience-intro">
          Brief'ten kitle çıkarılır ve her kanalda kaç kişiye ulaşılacağı sayılır. Bu en fazla
          {{ formatLimit(stageSeconds) }} sürer.
        </p>
        <p v-if="state.note" class="t-sm t-muted">{{ state.note }}</p>
      </template>

      <UiSkeleton
        v-else-if="state.kind === 'loading'"
        label="Kayıtlı kitle yükleniyor"
        :lines="4"
      />

      <!-- "İptal" sits on the status line, where it does not move; as a link it adds no
           height, so the line is the same in every state. -->
      <div v-else-if="state.kind === 'running'" class="audience-running">
        <UiStatus tone="info">Kitle çıkarılıyor</UiStatus>
        <span class="t-sm t-num t-muted">{{ progress }}</span>
        <UiButton variant="link" class="t-sm" @click="cancel">İptal</UiButton>
      </div>

      <template
        v-else-if="state.kind === 'ready' && state.preview.description && state.preview.counts"
      >
        <p class="t-lead audience-sentence">{{ state.preview.description.sentence }}</p>
        <ul class="audience-conditions t-body">
          <li v-for="(line, i) in state.preview.description.conditions" :key="i">{{ line }}</li>
        </ul>
        <div class="audience-count-block">
          <dl class="audience-counts">
            <UiFigure label="SMS" :value="counts.format(state.preview.counts.sms)" unit="kişi">
              izinli, telefonu kayıtlı
            </UiFigure>
            <UiFigure
              label="E-posta"
              :value="counts.format(state.preview.counts.email)"
              unit="kişi"
            >
              izinli, e-postası kayıtlı
            </UiFigure>
          </dl>
          <p v-if="state.preview.as_of" class="t-sm t-muted">
            {{ dateTime(state.preview.as_of, state.preview.zone) }} itibarıyla sayıldı. Onayda
            yeniden sayılır.
          </p>
          <UiDetails>
            <p v-for="w in state.preview.windows ?? []" :key="w.days">
              Son {{ w.days }} gün: {{ dateTime(w.start, state.preview.zone) }} ile
              {{ dateTime(w.end, state.preview.zone) }} arası.
            </p>
            <p v-if="state.preview.attempts > 0">
              Kural {{ state.preview.attempts }}. denemede kontrolden geçti.
            </p>
            <p v-else>Kayıtlı kural, şimdi yeniden sayıldı.</p>
          </UiDetails>
        </div>
      </template>

      <template v-else-if="state.kind === 'blocked'">
        <UiBanner tone="warning" title="Brief'in bir kısmı kitleye çevrilemedi.">
          <p>Uygulama şu ölçütleri hedefleyemiyor:</p>
          <ul>
            <li v-for="(item, i) in state.preview.unsupported_criteria" :key="i">
              {{ capitalize(item) }}
            </li>
          </ul>
          <p>Brief'i aşağıdaki ölçütlerle yeniden yazın; kitle yeniden çıkarılabilir.</p>
        </UiBanner>
        <!-- The one action comes right under the banner, before the reference list. -->
        <div class="audience-actions">
          <UiButton variant="primary" @click="emit('editBrief')">Brief'i düzenle</UiButton>
        </div>
        <section class="audience-catalog-block" aria-labelledby="audience-catalog-title">
          <h2 id="audience-catalog-title" class="t-h2">Kullanılabilen ölçütler</h2>
          <dl class="audience-catalog">
            <div
              v-for="f in state.preview.catalog ?? []"
              :key="f.field"
              class="audience-catalog-row"
            >
              <dt class="audience-catalog-label">{{ f.label }}</dt>
              <dd class="t-sm t-muted">{{ f.description }}</dd>
            </div>
          </dl>
        </section>
      </template>

      <UiBanner v-else-if="state.kind === 'failed'" tone="danger" :title="state.message">
        <p v-if="state.rejected">Teknik ekibe haber verin.</p>
        <p v-else>Kampanya olduğu gibi kaldı. Yeniden deneyebilirsiniz.</p>
      </UiBanner>
    </div>

    <div v-if="state.kind === 'idle'" class="audience-actions">
      <UiButton variant="primary" @click="run">Kitleyi çıkar</UiButton>
    </div>
    <div v-else-if="state.kind === 'failed'" class="audience-actions">
      <UiButton :variant="state.rejected ? undefined : 'primary'" @click="run"
        >Kitleyi yeniden çıkar</UiButton
      >
    </div>
    <div v-else-if="state.kind === 'ready'" class="audience-actions-block">
      <div class="audience-actions">
        <UiButton variant="primary" @click="emit('next')">Mesajlara geç</UiButton>
        <UiButton icon="refresh-cw" @click="run">Kitleyi yeniden çıkar</UiButton>
      </div>
      <!-- A new audience clears the saved messages (A-26); a failed run keeps both. -->
      <p v-if="hasContent" class="t-sm t-muted audience-warning">
        Kitleyi yeniden çıkarırsanız kayıtlı mesajlar silinir.
      </p>
    </div>
  </div>
</template>

<style scoped>
.audience-panel {
  display: grid;
  gap: var(--space-8);
}

.audience-live {
  display: grid;
  gap: var(--space-6);
}

.audience-intro,
.audience-sentence {
  max-width: var(--measure);
}

.audience-running {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1) var(--space-3);
  align-items: baseline;
}

.audience-conditions {
  display: grid;
  gap: var(--space-2);
  margin: 0;
  padding-left: var(--space-6);
}

.audience-count-block {
  display: grid;
  gap: var(--space-3);
  max-width: var(--measure);
}

.audience-counts {
  margin: 0;
}

.audience-catalog-block {
  display: grid;
  gap: var(--space-3);
}

.audience-catalog {
  display: grid;
  gap: var(--space-3);
  margin: 0;
  max-width: var(--measure);
}

.audience-catalog-row {
  align-items: baseline;
  display: grid;
  grid-template-columns: var(--label-width) 1fr;
  gap: var(--space-4);
}

.audience-catalog-label {
  font-weight: var(--font-weight-medium);
}

.audience-catalog-row dd {
  margin: 0;
}

@media (max-width: 40rem) {
  .audience-catalog-row {
    grid-template-columns: 1fr;
    gap: var(--space-1);
  }
}

.audience-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
}

.audience-actions-block {
  display: grid;
  gap: var(--space-2);
}

.audience-warning {
  max-width: var(--measure);
}
</style>
