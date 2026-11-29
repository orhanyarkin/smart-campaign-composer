<script setup lang="ts">
// The content step (SPEC §4.1 step 3, FR-CNT-09). "Mesajları üret" opens the stream and
// the three fields fill as Claude writes them, SMS first, each with its worst-case
// counter. A "Doğrulanıyor" status stays until the backend has checked the answer, and
// "Onaya geç" stays disabled until then. The attempt number and the elapsed time against
// the stage limit are always on screen while Claude works, with "İptal".
//
// Honest failure (the user's rule): a rejected answer stays with its problems in red
// until the next attempt clears it; a run that ends without copy (failed, canceled, a
// broken connection) clears the partial text and says what happened, that nothing was
// saved, and what to do next. The model's own words are never shown.
//
// Screen readers hear state changes from a polite live region: an attempt starting, a
// field complete, a rejected answer, the validated copy. Never the deltas or the timer.
import { computed, shallowRef } from 'vue'
import {
  CONTENT_FIELDS,
  fieldText,
  getContent,
  type Campaign,
  type ContentField,
  type ContentView,
  type RenderContext,
} from '../api/campaigns'
import {
  useContentStream,
  type FailureCode,
  type FieldProblem,
} from '../composables/useContentStream'
import { formatDuration } from '../composables/useElapsed'
import {
  countSMS,
  LIMITS,
  rendered,
  SMS_PART_UNITS,
  worstLength,
  worstName,
  type SMSEncoding,
} from '../composables/useLimits'
import ContentPreview from './ContentPreview.vue'
import UiBanner from './ui/UiBanner.vue'
import UiButton from './ui/UiButton.vue'
import UiCounter from './ui/UiCounter.vue'
import UiStatus from './ui/UiStatus.vue'

const {
  campaignId,
  stageSeconds,
  hasContent = false,
} = defineProps<{
  campaignId: string
  stageSeconds: number
  hasContent?: boolean
}>()
const emit = defineEmits<{
  updated: [campaign: Campaign]
  editBrief: []
  approve: []
  reload: []
}>()

const LABELS: Record<ContentField, string> = {
  'sms.body': 'SMS',
  'email.subject': 'E-posta konusu',
  'email.body': 'E-posta metni',
}

const { state, elapsed, start, cancel } = useContentStream(() => campaignId)
// The stored copy, for a page that opens on a campaign that already has it.
const stored = shallowRef<ContentView | null>(null)
const loading = shallowRef(hasContent)

async function loadStored() {
  loading.value = true
  try {
    stored.value = await getContent(campaignId)
  } catch {
    stored.value = null
  } finally {
    loading.value = false
  }
}
if (hasContent) {
  void loadStored()
}

async function generate() {
  stored.value = null
  const campaign = await start()
  if (campaign) {
    emit('updated', campaign)
  } else if (state.value.kind === 'superseded') {
    // Another tab started a newer generation; show what the campaign has now.
    await loadStored()
  }
}

/** The texts on screen: the stream's while it runs, else the validated or stored copy. */
const texts = computed<Record<ContentField, string> | null>(() => {
  const s = state.value
  if (s.kind === 'running') {
    return s.fields
  }
  // After superseded the stored copy is what the campaign has now, if the newer run
  // has saved one (FR-CNT-09).
  const copy =
    s.kind === 'validated'
      ? s.content
      : s.kind === 'idle' || s.kind === 'superseded'
        ? stored.value?.content
        : null
  if (!copy) {
    return null
  }
  return Object.fromEntries(CONTENT_FIELDS.map((f) => [f, fieldText(copy, f)])) as Record<
    ContentField,
    string
  >
})

const renderContext = computed<RenderContext | null>(() => {
  const s = state.value
  if (s.kind === 'running' || s.kind === 'validated') {
    return s.renderContext ?? stored.value?.render_context ?? null
  }
  return stored.value?.render_context ?? null
})

const ENCODINGS: Record<SMSEncoding, string> = {
  gsm7: 'GSM-7',
  gsm7_turkish: 'Türkçe GSM-7',
  ucs2: 'Unicode',
}
const number = new Intl.NumberFormat('tr-TR')

// How the worst-case SMS goes out, the same text the counter counts (FR-CNT-10). It is
// information: the 160-character limit is the check.
const smsParts = computed(() => {
  if (!texts.value || !renderContext.value) {
    return ''
  }
  const p = countSMS(rendered('sms.body', texts.value['sms.body'], renderContext.value))
  const single = number.format(SMS_PART_UNITS[p.encoding].single)
  return `${p.parts} SMS parçası: ${ENCODINGS[p.encoding]} ile ${number.format(p.units)} birim; tek parça ${single} birim.`
})

const validated = computed(
  () =>
    state.value.kind === 'validated' ||
    ((state.value.kind === 'idle' || state.value.kind === 'superseded') && !!stored.value?.content),
)

const problemsByField = computed(() => {
  const s = state.value
  const out: Record<string, FieldProblem[]> = {}
  for (const p of s.kind === 'running' ? s.problems : []) {
    ;(out[p.field] ??= []).push(p)
  }
  return out
})

const progress = computed(() => {
  const s = state.value
  if (s.kind !== 'running') {
    return ''
  }
  const limit = s.stageSeconds || stageSeconds
  // A second or third attempt says so on screen too, not only to screen readers.
  const retry = s.attempt > 1 ? 'Yeniden deneniyor · ' : ''
  return `${retry}Deneme ${s.attempt}/${s.of} · ${formatDuration(elapsed.seconds.value)} / ${formatDuration(limit)}`
})

// The fields before the one being written are complete.
const completed = computed<ContentField[]>(() => {
  const s = state.value
  if (s.kind !== 'running') {
    return []
  }
  const last = Math.max(...CONTENT_FIELDS.map((f, i) => (s.fields[f] !== '' ? i : -1)))
  return CONTENT_FIELDS.slice(0, Math.max(0, last))
})

const announcement = computed(() => {
  const s = state.value
  switch (s.kind) {
    case 'running': {
      if (s.problems.length > 0) {
        return `Metin kurallara uymadı: ${s.problems.length} sorun. ${s.attempt < s.of ? 'Yeniden denenecek.' : ''}`
      }
      const start =
        s.attempt > 1
          ? `Yeniden deneniyor, deneme ${s.attempt}/${s.of}.`
          : `Claude mesajları yazıyor, deneme ${s.attempt}/${s.of}.`
      const done = completed.value.map((f) => LABELS[f]).join(', ')
      return done ? `${start} ${done} tamamlandı.` : start
    }
    case 'validated':
      return 'Mesajlar doğrulandı. Onaya geçebilirsiniz.'
    case 'failed':
      return s.code === 'canceled' ? 'Üretim durduruldu. Kaydedilen içerik yok.' : ''
    default:
      return ''
  }
})

interface Failure {
  title: string
  body: string
  /** The action that fixes it: generate again, or edit the brief first. */
  editBrief: boolean
  /** Generating again cannot help: the same audience gives the same answer. */
  noRetry?: boolean
  /** The campaign changed elsewhere: load it as it is now, which opens the right step. */
  reload?: boolean
}

function failure(code: FailureCode, message: string): Failure {
  const nothingSaved = 'Hiçbir şey kaydedilmedi.'
  switch (code) {
    case 'generation_failed':
      return {
        title: 'Claude 3 denemede kurallara uyan bir metin yazamadı',
        body: `${nothingSaved} Son denemede kalan sorunlar:`,
        editBrief: false,
      }
    case 'llm_refused':
      return {
        title: 'Claude bu brief için mesaj yazmayı reddetti',
        body: `${nothingSaved} Brief'i değiştirip yeniden deneyin.`,
        editBrief: true,
      }
    case 'llm_timeout':
      return {
        title: 'Claude süresi içinde bitiremedi',
        body: `Üretim süre sınırında durdu. ${nothingSaved} Yeniden deneyebilirsiniz.`,
        editBrief: false,
      }
    case 'llm_unavailable':
      return {
        title: "Claude'a ulaşılamadı ya da yanıtı yarıda kesildi",
        body: `${nothingSaved} Biraz sonra yeniden deneyin.`,
        editBrief: false,
      }
    case 'broken':
      return {
        title: 'Bağlantı koptu',
        body: `Üretim durduruldu. ${nothingSaved} Yeniden üretebilirsiniz.`,
        editBrief: false,
      }
    case 'sms_budget_too_small':
      return {
        title: "SMS'te metne yer kalmıyor",
        body: `${message} En uzun isim, bağlantı ve yasal metin 160 karakterin çoğunu kullanıyor. Claude'a istek gönderilmedi.`,
        editBrief: true,
        noRetry: true,
      }
    case 'brief_changed':
      return {
        title: 'Brief bu sırada değişti',
        body: `${nothingSaved} Yeni brief'in kitlesi henüz çıkarılmadı; güncel durumu yükleyin.`,
        editBrief: false,
        reload: true,
      }
    case 'audience_blocked':
      return {
        title: 'Önce kullanılabilir bir kitle gerekli',
        body: message,
        editBrief: true,
        noRetry: true,
      }
    case 'audience_required':
      // The audience was cleared elsewhere: the campaign as it is now leads to that step.
      return {
        title: 'Önce kitleyi çıkarın',
        body: 'Kampanyanın kullanılabilir bir kitlesi yok. Güncel durumu yükleyip kitle adımına geçin.',
        editBrief: false,
        reload: true,
      }
    case 'campaign_approved':
      return {
        title: 'Kampanya onaylanmış',
        body: 'Onaylanmış bir kampanyanın mesajları değiştirilemez.',
        editBrief: false,
      }
    case 'network':
      return {
        title: 'Sunucuya ulaşılamadı',
        body: `${nothingSaved} Bağlantıyı kontrol edip yeniden deneyin.`,
        editBrief: false,
      }
    default:
      return {
        title: 'Beklenmeyen bir hata oluştu',
        body: `${nothingSaved} Yeniden deneyebilirsiniz.`,
        editBrief: false,
      }
  }
}

const fail = computed(() => {
  const s = state.value
  return s.kind === 'failed' && s.code !== 'canceled'
    ? { ...failure(s.code, s.message), problems: s.problems }
    : null
})

function problemLabel(p: FieldProblem): string {
  return p.field in LABELS ? `${LABELS[p.field as ContentField]}: ${p.message}` : p.message
}

const previews = computed(() => {
  const t = texts.value
  const rc = renderContext.value
  if (!t || !rc || !validated.value) {
    return null
  }
  return {
    name: worstName(rc),
    sms: rendered('sms.body', t['sms.body'], rc),
    email: `${rendered('email.subject', t['email.subject'], rc)}\n\n${rendered('email.body', t['email.body'], rc)}`,
  }
})
</script>

<template>
  <div class="content-editor">
    <p class="visually-hidden" aria-live="polite">{{ announcement }}</p>

    <div v-if="state.kind === 'running'" class="content-status">
      <UiStatus tone="info">Doğrulanıyor</UiStatus>
      <span class="t-sm t-num t-muted">{{ progress }}</span>
    </div>
    <div v-else-if="validated" class="content-status">
      <UiStatus tone="success">Doğrulandı</UiStatus>
      <span v-if="state.kind === 'validated'" class="t-sm t-muted"
        >{{ state.attempts }}. denemede doğrulandı.</span
      >
      <span v-else class="t-sm t-muted">Kayıtlı mesajlar.</span>
    </div>

    <p v-if="loading" class="t-sm t-muted">Kayıtlı mesajlar yükleniyor…</p>
    <p v-else-if="state.kind === 'idle' && !texts" class="t-body t-muted content-intro">
      Claude brief'e ve kitleye göre bir SMS ve bir e-posta yazar. Metinler alan alan akar; backend
      doğrulamadan onaya geçilemez.
    </p>
    <p v-if="state.kind === 'failed' && state.code === 'canceled'" class="t-sm t-muted">
      Üretim durduruldu. Kaydedilen içerik yok.
    </p>

    <UiBanner v-if="fail" tone="danger" :title="fail.title">
      <p>{{ fail.body }}</p>
      <ul v-if="fail.problems.length > 0" class="content-problems">
        <li v-for="(p, i) in fail.problems" :key="i">{{ problemLabel(p) }}</li>
      </ul>
    </UiBanner>
    <UiBanner
      v-if="state.kind === 'superseded'"
      tone="info"
      title="Bu üretimin yerini daha yeni bir üretim aldı"
    >
      <p v-if="loading">Kampanyanın güncel durumu yükleniyor.</p>
      <p v-else-if="stored?.content">Kampanyanın kayıtlı mesajları gösteriliyor.</p>
      <p v-else>
        Yeni üretim başka bir sekmede sürüyor; bittiğinde sayfayı yenileyin. Bu üretimden hiçbir şey
        kaydedilmedi.
      </p>
    </UiBanner>

    <div v-if="texts" class="content-fields">
      <section
        v-for="field in CONTENT_FIELDS"
        :key="field"
        class="content-field"
        :aria-label="LABELS[field]"
      >
        <div class="content-field-head">
          <h3 class="t-label">{{ LABELS[field] }}</h3>
          <UiCounter
            v-if="renderContext"
            :value="worstLength(field, texts[field], renderContext)"
            :limit="LIMITS[field]"
          />
        </div>
        <p
          class="content-field-text t-body"
          :class="{ 'content-field-text--invalid': problemsByField[field] }"
        >
          {{ texts[field] }}
        </p>
        <p
          v-if="field === 'sms.body' && smsParts"
          class="content-field-note t-sm t-muted t-num"
          data-testid="sms-parts"
        >
          {{ smsParts }}
        </p>
        <ul v-if="problemsByField[field]" class="content-field-problems t-sm">
          <li v-for="(p, i) in problemsByField[field]" :key="i">{{ p.message }}</li>
        </ul>
      </section>
      <ul v-if="problemsByField['']" class="content-field-problems t-sm">
        <li v-for="(p, i) in problemsByField['']" :key="i">{{ p.message }}</li>
      </ul>
      <p v-if="renderContext" class="t-sm t-muted">
        Sayaçlar en uzun isimle ({{ worstName(renderContext) }}), bağlantı ve yasal metinle sayar.
      </p>
    </div>

    <div v-if="previews" class="content-previews">
      <ContentPreview :label="`SMS, ${previews.name} adına`" :text="previews.sms" />
      <ContentPreview :label="`E-posta, ${previews.name} adına`" :text="previews.email" />
    </div>

    <div class="content-actions">
      <UiButton v-if="state.kind === 'running'" variant="ghost" @click="cancel">İptal</UiButton>
      <template v-else-if="fail?.editBrief">
        <UiButton variant="primary" @click="emit('editBrief')">Brief'i düzenle</UiButton>
        <UiButton v-if="!fail.noRetry" icon="refresh-cw" @click="generate">Yeniden üret</UiButton>
      </template>
      <UiButton v-else-if="fail?.reload" variant="primary" @click="emit('reload')"
        >Güncel durumu yükle</UiButton
      >
      <UiButton v-else-if="!validated && !loading" variant="primary" @click="generate">{{
        state.kind === 'idle' ? 'Mesajları üret' : 'Yeniden üret'
      }}</UiButton>
      <UiButton v-else-if="validated" icon="refresh-cw" @click="generate">Yeniden üret</UiButton>
      <UiButton variant="primary" :disabled="!validated" @click="emit('approve')"
        >Onaya geç</UiButton
      >
    </div>
  </div>
</template>

<style scoped>
.content-editor {
  display: grid;
  gap: var(--space-6);
}

.content-status {
  align-items: baseline;
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
}

.content-intro {
  max-width: var(--measure);
}

.content-fields {
  display: grid;
  gap: var(--space-6);
}

.content-field {
  display: grid;
  gap: var(--space-2);
}

.content-field-head {
  align-items: baseline;
  display: flex;
  gap: var(--space-4);
  justify-content: space-between;
  max-width: var(--measure);
}

.content-field-head h3 {
  margin: 0;
}

.content-field-text {
  background: var(--surface);
  border: var(--border-width) solid var(--border);
  border-radius: var(--radius-md);
  margin: 0;
  max-width: var(--measure);
  min-height: var(--control-height);
  overflow-wrap: anywhere;
  padding: var(--space-3);
  white-space: pre-wrap;
}

.content-field-text--invalid {
  border-color: var(--danger);
}

.content-field-note {
  margin: 0;
  max-width: var(--measure);
}

.content-field-problems,
.content-problems {
  color: var(--danger);
  display: grid;
  gap: var(--space-1);
  margin: 0;
  max-width: var(--measure);
  padding-left: var(--space-6);
}

.content-problems {
  color: inherit;
}

.content-previews {
  display: grid;
  gap: var(--space-6);
}

.content-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
}
</style>
