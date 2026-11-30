<script setup lang="ts">
// The content step (SPEC §4.1 step 3, FR-CNT-09). "Mesajları üret" opens the stream and
// the SMS and the email fill as Claude writes them, SMS first. Approval opens only once
// the backend has checked the answer.
//
// Written for the marketer (ui-taste "Writing for the marketer"):
// - each message shows as the customer gets it, with the audience's longest name, the
//   link and the legal footer, and what the app adds marked (FR-CNT-13);
// - the SMS says how many messages it goes out as; the character counts, and why it
//   takes that many, are in "SMS ayrıntıları" (FR-CNT-10);
// - the status says this moment, with no subject: writing, rewriting a rejected answer,
//   checked. The attempt and the elapsed time against the limit stay on screen as a
//   muted line next to it, in words (FR-CNT-09).
//
// Honest failure (the user's rule, slice 2, changed after it): a rejected answer that
// Claude will rewrite is not an error for the marketer, who cannot act on it. Its text
// stays, dimmed, with "yeniden yazılıyor", until the next attempt clears it; it is
// never red and its problems are not listed. A run that ends without copy (failed,
// canceled, a broken connection) clears the partial text and says what happened, that
// nothing was saved, and what to do next. After the last attempt, the problems are
// listed in the marketer's words from their codes; the repair notes written for the
// model, and the model's own words, never reach the screen (D-21).
//
// Screen readers hear state changes from a polite live region: an attempt starting, a
// field complete, a rejected answer, the checked copy. Never the deltas or the timer.
import { computed, shallowRef } from 'vue'
import {
  CONTENT_FIELDS,
  fieldText,
  getContent,
  runeCount,
  type Campaign,
  type ContentField,
  type ContentView,
  type RenderContext,
} from '../api/campaigns'
import { problemSentences } from '../api/problems'
import { useContentStream, type FailureCode } from '../composables/useContentStream'
import { formatElapsed, formatLimit } from '../composables/useElapsed'
import {
  countSMS,
  LIMITS,
  rendered,
  segments,
  worstLength,
  worstName,
} from '../composables/useLimits'
import ContentPreview from './ContentPreview.vue'
import UiBanner from './ui/UiBanner.vue'
import UiButton from './ui/UiButton.vue'
import UiDetails from './ui/UiDetails.vue'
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

const validated = computed(
  () =>
    state.value.kind === 'validated' ||
    ((state.value.kind === 'idle' || state.value.kind === 'superseded') && !!stored.value?.content),
)

const running = computed(() => state.value.kind === 'running')
/** A rejected answer that is about to be rewritten. */
const rejected = computed(() => state.value.kind === 'running' && state.value.problems.length > 0)

const number = new Intl.NumberFormat('tr-TR')

// The status line: what is happening now, then the attempt and the time as a muted note.
const statusLabel = computed(() => {
  const s = state.value
  if (s.kind !== 'running') {
    return ''
  }
  if (s.problems.length > 0) {
    return 'Mesajlar kurallara uymadı, yeniden yazılıyor'
  }
  return s.attempt > 1 ? 'Mesajlar yeniden yazılıyor' : 'Mesajlar yazılıyor'
})

const progress = computed(() => {
  const s = state.value
  if (s.kind !== 'running') {
    return ''
  }
  const limit = s.stageSeconds || stageSeconds
  const attempt = s.attempt > 1 ? `${s.attempt}. deneme · ` : ''
  return `${attempt}${formatElapsed(elapsed.seconds.value)} · en fazla ${formatLimit(limit)}`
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
        return 'Mesajlar kurallara uymadı, yeniden yazılıyor.'
      }
      const start = s.attempt > 1 ? 'Mesajlar yeniden yazılıyor.' : 'Mesajlar yazılıyor.'
      const done = completed.value.map((f) => LABELS[f]).join(', ')
      return done ? `${start} ${done} tamamlandı.` : start
    }
    case 'validated':
      return 'Mesajlar kontrolden geçti. Onaya geçebilirsiniz.'
    case 'failed':
      return s.code === 'canceled' ? 'Durduruldu. Hiçbir şey kaydedilmedi.' : ''
    default:
      return ''
  }
})

type Action = 'retry' | 'editBrief' | 'reload'

interface Failure {
  title: string
  body: string
  /** The action that fixes it, and one more where it helps. */
  primary: Action
  secondary?: Action
}

function failure(code: FailureCode, message: string): Failure {
  const nothingSaved = 'Hiçbir şey kaydedilmedi.'
  switch (code) {
    case 'generation_failed':
      return {
        title: '3 denemede kurallara uyan mesajlar yazılamadı.',
        body: `${nothingSaved} Son denemede şunlar kurallara uymuyordu:`,
        primary: 'retry',
        secondary: 'editBrief',
      }
    case 'llm_refused':
      return {
        title: 'Bu brief için mesaj yazma isteği reddedildi.',
        body: `${nothingSaved} Brief'i değiştirip yeniden deneyin.`,
        primary: 'editBrief',
        secondary: 'retry',
      }
    case 'llm_timeout':
      return {
        title: 'Yanıt süresi içinde gelmedi.',
        body: `${nothingSaved} Yeniden deneyebilirsiniz.`,
        primary: 'retry',
      }
    case 'llm_unavailable':
      return {
        title: 'Yapay zekâ hizmetine ulaşılamadı ya da yanıt yarıda kesildi.',
        body: `${nothingSaved} Biraz sonra yeniden deneyin.`,
        primary: 'retry',
      }
    case 'broken':
      return {
        title: 'Bağlantı koptu.',
        body: `Mesajlar yarıda kaldı. ${nothingSaved} Yeniden üretebilirsiniz.`,
        primary: 'retry',
      }
    case 'sms_budget_too_small':
      return {
        title: "SMS'te metne yer kalmıyor.",
        body: `${message} En uzun isim, bağlantı ve yasal metin 160 karakterin çoğunu kullanıyor. Mesaj yazımı başlatılmadı.`,
        primary: 'editBrief',
      }
    case 'brief_changed':
      return {
        title: 'Brief bu sırada değişti.',
        body: `${nothingSaved} Yeni brief'in kitlesi henüz çıkarılmadı; güncel durumu yükleyin.`,
        primary: 'reload',
      }
    case 'audience_blocked':
      return {
        title: 'Önce kullanılabilir bir kitle gerekli.',
        body: message,
        primary: 'editBrief',
      }
    case 'audience_required':
      // The audience was cleared elsewhere: the campaign as it is now leads to that step.
      return {
        title: 'Önce kitleyi çıkarın.',
        body: 'Kampanyanın kullanılabilir bir kitlesi yok. Güncel durumu yükleyip kitle adımına geçin.',
        primary: 'reload',
      }
    case 'campaign_approved':
      return {
        title: 'Kampanya onaylanmış.',
        body: 'Onaylanmış bir kampanyanın mesajları değiştirilemez.',
        primary: 'reload',
      }
    case 'network':
      return {
        title: 'Sunucuya ulaşılamadı.',
        body: `${nothingSaved} Bağlantıyı kontrol edip yeniden deneyin.`,
        primary: 'retry',
      }
    default:
      return {
        title: 'Beklenmeyen bir hata oluştu.',
        body: `${nothingSaved} Yeniden deneyebilirsiniz.`,
        primary: 'retry',
      }
  }
}

const fail = computed(() => {
  const s = state.value
  return s.kind === 'failed' && s.code !== 'canceled'
    ? { ...failure(s.code, s.message), problems: problemSentences(s.problems) }
    : null
})

const ACTION_LABELS: Record<Action, string> = {
  retry: 'Yeniden üret',
  editBrief: "Brief'i düzenle",
  reload: 'Güncel durumu yükle',
}

function act(action: Action) {
  if (action === 'retry') {
    void generate()
  } else if (action === 'editBrief') {
    emit('editBrief')
  } else {
    emit('reload')
  }
}

// The messages as the customer gets them, with the longest name of the audience.
const preview = computed(() => {
  const t = texts.value
  const rc = renderContext.value
  if (!t || !rc) {
    return null
  }
  const partial = running.value
  return {
    sms: segments('sms.body', t['sms.body'], rc, partial),
    subject: segments('email.subject', t['email.subject'], rc, partial),
    email: segments('email.body', t['email.body'], rc, partial),
  }
})

// Whose name the messages show: the longest one in the audience, which every count on
// the screen is made with, or the greeting for those without a name when it is longer.
const recipient = computed(() => {
  const rc = renderContext.value
  if (!rc) {
    return ''
  }
  const name = worstName(rc)
  return runeCount(rc.longest_name) >= runeCount(rc.fallback)
    ? `Örnek alıcı: ${name}, kitledeki en uzun isim.`
    : `Örnek alıcı: adı kayıtlı olmayan bir kişi, "${name}" diye hitap edilir.`
})

// How the SMS goes out and why, from the copy that passed the checks (FR-CNT-10). While
// Claude writes, the count would change with every word, so it waits for the result.
const sms = computed(() => {
  const t = texts.value
  const rc = renderContext.value
  if (!t || !rc || !validated.value) {
    return null
  }
  const p = countSMS(rendered('sms.body', t['sms.body'], rc))
  const length = worstLength('sms.body', t['sms.body'], rc)
  const why =
    p.parts <= 1
      ? ''
      : p.encoding === 'gsm7_turkish'
        ? "ç, ğ, ı ve ş gibi harfler SMS'te iki karakter yer tuttuğu için metin tek SMS'e sığmıyor."
        : p.encoding === 'gsm7'
          ? "€ ve köşeli ayraç gibi bazı işaretler SMS'te iki karakter yer tuttuğu için metin tek SMS'e sığmıyor."
          : "Metinde SMS'in desteklemediği bir karakter olduğu için her SMS'e en fazla 70 karakter sığıyor."
  return {
    parts: p.parts,
    sentence: `En uzun isimle ${number.format(p.parts)} SMS olarak gidecek.`,
    length: `En uzun isimle ${number.format(length)} karakter, sınır ${number.format(LIMITS['sms.body'])}.`,
    why,
  }
})

const email = computed(() => {
  const t = texts.value
  const rc = renderContext.value
  if (!t || !rc || !validated.value) {
    return null
  }
  const subject = worstLength('email.subject', t['email.subject'], rc)
  const body = worstLength('email.body', t['email.body'], rc)
  return {
    subject: `Konu en uzun isimle ${number.format(subject)} karakter, sınır ${number.format(LIMITS['email.subject'])}.`,
    body: `Metin, bağlantı ve yasal metinle ${number.format(body)} karakter, sınır ${number.format(LIMITS['email.body'])}.`,
  }
})

const attemptsNote = computed(() => {
  const s = state.value
  return s.kind === 'validated' ? `${s.attempts}. denemede geçti ve kaydedildi.` : 'Kaydedildi.'
})
</script>

<template>
  <div class="content-editor">
    <p class="visually-hidden" aria-live="polite">{{ announcement }}</p>

    <!-- "İptal" sits on the status line, where it does not move while the messages
         grow below it; as a link it adds no height, so the line is the same while
         the messages are written and once they are checked (ui-taste "Hierarchy, spacing and
         alignment"). -->
    <div v-if="running || validated" class="content-status-block">
      <div class="content-status">
        <template v-if="running">
          <UiStatus tone="info">{{ statusLabel }}</UiStatus>
          <span class="t-sm t-num t-muted">{{ progress }}</span>
          <UiButton variant="link" class="t-sm" @click="cancel">İptal</UiButton>
        </template>
        <template v-else>
          <UiStatus tone="success">Kontrolden geçti</UiStatus>
          <span class="t-sm t-muted">{{ attemptsNote }}</span>
        </template>
      </div>
      <UiDetails v-if="validated" summary="Neler kontrol edildi?">
        <ul class="content-checks">
          <li>Karakter sınırları, en uzun isim, bağlantı ve yasal metin dahil.</li>
          <li>Brief'te olmayan bir oran, tutar ya da tarih yazılmadığı.</li>
          <li>Kendi yazdığı bir bağlantı ya da adres olmadığı; bağlantıyı uygulama ekler.</li>
          <li>SMS sayısını artıran karakterler (emoji, şapkalı harf) olmadığı.</li>
          <li>İsmin yalnızca hitap olarak kullanıldığı.</li>
        </ul>
      </UiDetails>
    </div>

    <p v-if="loading" class="t-sm t-muted">Kayıtlı mesajlar yükleniyor…</p>
    <p v-else-if="state.kind === 'idle' && !texts" class="t-body t-muted content-intro">
      Brief'e ve kitleye göre bir SMS ve bir e-posta yazılır. Mesajlar kurallara uygunluk için
      kontrol edilir; kontrolden geçmeden onaya geçilemez. Bu en fazla
      {{ formatLimit(stageSeconds) }} sürer.
    </p>
    <p v-if="state.kind === 'failed' && state.code === 'canceled'" class="t-sm t-muted">
      Durduruldu. Hiçbir şey kaydedilmedi.
    </p>

    <UiBanner v-if="fail" tone="danger" :title="fail.title">
      <p>{{ fail.body }}</p>
      <ul v-if="fail.problems.length > 0">
        <li v-for="(p, i) in fail.problems" :key="i">{{ p }}</li>
      </ul>
      <p v-if="fail.problems.length > 0">
        Yeniden üretebilir ya da brief'i sadeleştirip yeniden deneyebilirsiniz.
      </p>
    </UiBanner>
    <UiBanner
      v-if="state.kind === 'superseded'"
      tone="info"
      title="Mesajlar başka bir yerde yeniden üretildi."
    >
      <p v-if="loading">Kampanyanın güncel durumu yükleniyor.</p>
      <p v-else-if="stored?.content">Kampanyanın kayıtlı mesajları gösteriliyor.</p>
      <p v-else>
        Yeni üretim başka bir sekmede sürüyor; bittiğinde sayfayı yenileyin. Bu üretimden hiçbir şey
        kaydedilmedi.
      </p>
    </UiBanner>

    <template v-if="preview">
      <!-- Once per section, plainly: the messages are written by AI. No model or
           assistant name: the model comes from the configuration, and the marketer does
           not need it (ui-taste "Writing for the marketer"). -->
      <div class="content-about">
        <p class="t-label t-muted content-origin">Yapay zekâ ile hazırlandı</p>
        <!-- The legend explains the marks of usable copy; a rejected draft says what it is
             in words instead, so muted text keeps one meaning (added by the app). -->
        <p v-if="!rejected" class="t-sm t-muted content-legend">
          {{ recipient }} Altı çizili yerler kişiye göre değişir, gri metin otomatik eklenir.
        </p>
      </div>

      <section class="content-message" aria-label="SMS">
        <div class="content-message-head">
          <h2 class="t-h2">SMS</h2>
          <p v-if="rejected" class="t-sm t-muted">Bu taslak kullanılmayacak.</p>
          <p
            v-else-if="sms"
            class="t-sm t-num"
            :class="sms.parts > 1 ? 'content-cost' : 't-muted'"
            data-testid="sms-parts"
          >
            {{ sms.sentence }}
          </p>
        </div>
        <ContentPreview :body="preview.sms" :dimmed="rejected" />
        <UiDetails v-if="sms" summary="SMS ayrıntıları">
          <p class="t-num">{{ sms.length }}</p>
          <p v-if="sms.why">{{ sms.why }} Daha kısa isimli kişilere daha az SMS gidebilir.</p>
          <p>Bağlantı ve yasal metin otomatik eklenir ve sayıma dahildir.</p>
        </UiDetails>
      </section>

      <section class="content-message" aria-label="E-posta">
        <div class="content-message-head">
          <h2 class="t-h2">E-posta</h2>
          <p v-if="rejected" class="t-sm t-muted">Bu taslak kullanılmayacak.</p>
        </div>
        <ContentPreview
          :subject="preview.subject"
          :body="preview.email"
          :dimmed="rejected"
          :reserve="running"
        />
        <UiDetails v-if="email" summary="E-posta ayrıntıları">
          <p class="t-num">{{ email.subject }}</p>
          <p class="t-num">{{ email.body }}</p>
        </UiDetails>
      </section>
    </template>

    <div v-if="!running" class="content-actions-block">
      <div class="content-actions">
        <template v-if="fail">
          <UiButton variant="primary" @click="act(fail.primary)">{{
            ACTION_LABELS[fail.primary]
          }}</UiButton>
          <UiButton v-if="fail.secondary" @click="act(fail.secondary)">{{
            ACTION_LABELS[fail.secondary]
          }}</UiButton>
        </template>
        <template v-else-if="validated">
          <UiButton variant="primary" @click="emit('approve')">Onaya geç</UiButton>
          <UiButton icon="refresh-cw" @click="generate">Yeniden üret</UiButton>
        </template>
        <UiButton v-else-if="!loading" variant="primary" @click="generate">{{
          state.kind === 'idle' ? 'Mesajları üret' : 'Yeniden üret'
        }}</UiButton>
      </div>
      <!-- A new run clears the saved copy at once (A-26), so a failed one leaves none. -->
      <p v-if="validated" class="t-sm t-muted content-warning">
        Yeniden üretirseniz kayıtlı mesajlar silinir; yenileri kontrolden geçmezse mesaj kalmaz.
      </p>
    </div>
  </div>
</template>

<style scoped>
.content-editor {
  display: grid;
  gap: var(--space-8);
}

.content-about,
.content-status-block,
.content-actions-block {
  display: grid;
  gap: var(--space-2);
}

.content-status {
  align-items: baseline;
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1) var(--space-3);
}

.content-intro,
.content-legend,
.content-warning {
  max-width: var(--measure);
}

.content-message {
  display: grid;
  gap: var(--space-2);
}

.content-message-head {
  align-items: baseline;
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1) var(--space-4);
  justify-content: space-between;
  max-width: var(--measure);
}

.content-cost {
  color: var(--text);
  font-weight: var(--font-weight-medium);
}

.content-checks {
  display: grid;
  gap: var(--space-1);
  margin: 0;
  padding-left: var(--space-6);
}

.content-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
}
</style>
