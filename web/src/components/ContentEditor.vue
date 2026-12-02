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
// - once checked, the messages render for the longest name or for a recipient without a
//   name, and each can be edited in place (ContentMessages, FR-CNT-11). An edit is saved
//   over the copy it was based on; a new generation then deletes it, so "Yeniden üret"
//   asks first (A-26);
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
import { computed, shallowRef, watch } from 'vue'
import {
  CONTENT_FIELDS,
  fieldText,
  getContent,
  type Campaign,
  type Channel,
  type ContentCopy,
  type ContentField,
  type ContentView,
  type RenderContext,
} from '../api/campaigns'
import { problemSentences } from '../api/problems'
import { useContentStream, type FailureCode } from '../composables/useContentStream'
import { formatElapsed, formatLimit } from '../composables/useElapsed'
import ContentMessages from './ContentMessages.vue'
import UiBanner from './ui/UiBanner.vue'
import UiButton from './ui/UiButton.vue'
import UiDetails from './ui/UiDetails.vue'
import UiSkeleton from './ui/UiSkeleton.vue'
import UiStatus from './ui/UiStatus.vue'

const {
  campaignId,
  stageSeconds,
  hasContent = false,
  edited = false,
  openEdit = null,
} = defineProps<{
  campaignId: string
  stageSeconds: number
  hasContent?: boolean
  /** The stored copy was edited by the marketer (FR-CNT-11). */
  edited?: boolean
  /** A message to open for editing at once, with why (an approval it no longer fits). */
  openEdit?: { channel: Channel; notice: string } | null
}>()
const emit = defineEmits<{
  updated: [campaign: Campaign]
  editBrief: []
  approve: []
  reload: []
  /** The edit the approval asked for was used; the page drops it. */
  openSpent: []
  /** Messages are shown: edited or not; null when none are. */
  origin: [edited: boolean | null]
}>()

const LABELS: Record<ContentField, string> = {
  'sms.body': 'SMS',
  'email.subject': 'E-posta konusu',
  'email.body': 'E-posta metni',
}

const { state, elapsed, start, cancel, reset } = useContentStream(() => campaignId)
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
  if (openEdit) {
    emit('openSpent')
  }
  confirming.value = false
  justEdited.value = false
  savedOwnEdit.value = false
  conflict.value = ''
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
  /**
   * The action that fixes it, and one more where it helps. A failure the marketer
   * cannot fix has no primary action, only a quiet retry for after it is fixed.
   */
  primary?: Action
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
    case 'llm_rejected':
      // Our request is at fault, not the service: a retry gets the same answer until
      // the settings are fixed (the code tour's B1). A technical problem, not the
      // brief's (the user's words, the ux-reviewer's U2).
      return {
        title: 'Teknik bir sorun oluştu.',
        body: `${nothingSaved} Teknik ekibe haber verin.`,
        secondary: 'retry',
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
        body: `${nothingSaved} Yeni brief'in kitlesi henüz çıkarılmadı. Güncel durumu yükleyin.`,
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

// The copy on screen and the hash it is saved under, for an edit.
const current = computed<{ content: ContentCopy; hash: string } | null>(() => {
  const s = state.value
  if (s.kind === 'validated') {
    return { content: s.content, hash: s.hash }
  }
  if ((s.kind === 'idle' || s.kind === 'superseded') && stored.value?.content) {
    return { content: stored.value.content, hash: stored.value.content_hash ?? '' }
  }
  return null
})

// While a message is being edited, its own buttons save or drop it; the step's actions
// wait.
const editingMessage = shallowRef(false)
// The copy shown is an edited one, from this visit or another tab.
const justEdited = shallowRef(false)
// The marketer's own edit was the last save. After a conflict the copy shown can be
// edited too, by someone else, so the status must not say the marketer's was saved
// (the ux-reviewer's U1, 11b).
const savedOwnEdit = shallowRef(false)
// "Yeniden üret" asked first, since it deletes the edit (A-26).
const confirming = shallowRef(false)
// The copy changed elsewhere while the marketer edited it.
const conflict = shallowRef('')

const isEdited = computed(() => justEdited.value || (edited && !(state.value.kind === 'validated')))

// The page puts "Yapay zekâ ile hazırlandı" beside its title while messages are shown
// (ContentOrigin): whether they were edited, or null when there are none.
watch(
  () => (texts.value && renderContext.value ? isEdited.value : null),
  (origin) => emit('origin', origin),
  { immediate: true },
)

/** Shows the campaign's copy as it is now: after a saved edit, or another tab's. */
function showCopy(campaign: Campaign, note: string, own: boolean) {
  const rc = renderContext.value
  if (campaign.content && rc) {
    stored.value = {
      content: campaign.content,
      content_hash: campaign.content_hash,
      render_context: rc,
    }
  }
  reset()
  justEdited.value = campaign.content_edited
  savedOwnEdit.value = own
  conflict.value = note
  emit('updated', campaign)
}

function onSaved(campaign: Campaign) {
  showCopy(campaign, '', true)
}

function onConflict(campaign: Campaign, code: string) {
  if (code === 'campaign_approved') {
    emit('reload')
    return
  }
  showCopy(
    campaign,
    'Mesajlar bu sırada başka bir yerde değişti. Değişikliğiniz kaydedilmedi. Güncel hâli gösteriliyor.',
    false,
  )
}

// The edit the approval asked for opens once (the slice review's M1): when it closes, or
// a new generation starts, it is spent, and the page that owns it drops it, so no
// later mount of the messages opens it again with an old notice.
function onEditing(open: boolean) {
  editingMessage.value = open
  if (!open && openEdit) {
    emit('openSpent')
  }
}

function regenerate() {
  if (isEdited.value && !confirming.value) {
    confirming.value = true
    return
  }
  void generate()
}

const mode = computed<'running' | 'rejected' | 'checked'>(() =>
  running.value ? (rejected.value ? 'rejected' : 'running') : 'checked',
)

const attemptsNote = computed(() => {
  const s = state.value
  if (s.kind === 'validated') {
    return `${s.attempts}. denemede geçti ve kaydedildi.`
  }
  // Under a conflict the banner says what is shown and that the change was not saved, so
  // the status adds no save word (the ux-reviewer's round 2 on U1).
  if (conflict.value) {
    return ''
  }
  return savedOwnEdit.value ? 'Değişikliğiniz kaydedildi.' : 'Kaydedildi.'
})
</script>

<template>
  <div class="content-editor">
    <p class="visually-hidden" aria-live="polite">{{ announcement }}</p>

    <!-- "İptal" sits on the status line, where it does not move while the messages
         grow below it; as a link it adds no height, so the line is the same while
         the messages are written and once they are checked (ui-taste "Hierarchy, spacing and
         alignment"). -->
    <div v-if="(running || validated) && !editingMessage" class="content-status-block">
      <div class="content-status">
        <template v-if="running">
          <UiStatus tone="info">{{ statusLabel }}</UiStatus>
          <span class="t-sm t-num t-muted">{{ progress }}</span>
          <UiButton variant="link" class="t-sm" @click="cancel">İptal</UiButton>
        </template>
        <template v-else>
          <UiStatus tone="success">Kontrolden geçti</UiStatus>
          <span v-if="attemptsNote" class="t-sm t-muted">{{ attemptsNote }}</span>
        </template>
      </div>
      <UiDetails v-if="validated" summary="Neler kontrol edildi?">
        <ul class="content-checks">
          <li>Karakter sınırları, en uzun isim, bağlantı ve yasal metin dahil.</li>
          <li>Brief'te olmayan bir oran, tutar ya da tarih yazılmadığı.</li>
          <li>Kendi yazdığı bir bağlantı ya da adres olmadığı (bağlantıyı uygulama ekler).</li>
          <li v-if="!isEdited">SMS sayısını artıran karakterler (emoji, şapkalı harf) olmadığı.</li>
          <li>İsmin yalnızca hitap olarak kullanıldığı.</li>
        </ul>
      </UiDetails>
    </div>

    <!-- Loading keeps the final layout: the headings are known, the messages wait. -->
    <div v-if="loading" class="content-loading">
      <UiSkeleton label="Kayıtlı mesajlar yükleniyor" :lines="2" />
      <section class="content-loading-message" aria-label="SMS">
        <h2 class="t-h2">SMS</h2>
        <UiSkeleton box :lines="3" />
      </section>
      <section class="content-loading-message" aria-label="E-posta">
        <h2 class="t-h2">E-posta</h2>
        <UiSkeleton box :lines="9" />
      </section>
    </div>
    <p v-else-if="state.kind === 'idle' && !texts" class="t-body t-muted content-intro">
      Brief'e ve kitleye göre bir SMS ile bir e-posta yazılır ve kurallara uygunluk için kontrol
      edilir. Bu en fazla {{ formatLimit(stageSeconds) }} sürer. Kontrolden geçmeden onaya
      geçilemez.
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
    <UiBanner v-if="conflict" tone="info" :title="conflict" />
    <UiBanner
      v-if="state.kind === 'superseded'"
      tone="info"
      title="Mesajlar başka bir yerde yeniden üretildi."
    >
      <p v-if="loading">Kampanyanın güncel durumu yükleniyor.</p>
      <p v-else-if="stored?.content">Kampanyanın kayıtlı mesajları gösteriliyor.</p>
      <p v-else>
        Yeni üretim başka bir sekmede sürüyor. Bittiğinde sayfayı yenileyin. Bu üretimden hiçbir şey
        kaydedilmedi.
      </p>
    </UiBanner>

    <ContentMessages
      v-if="texts && renderContext"
      :texts="texts"
      :render-context="renderContext"
      :mode="mode"
      :edit="
        validated && current
          ? { campaignId, copy: current.content, contentHash: current.hash }
          : null
      "
      :open="openEdit"
      @saved="onSaved"
      @conflict="onConflict"
      @editing="onEditing"
    />

    <div v-if="!running && !editingMessage" class="content-actions-block">
      <!-- A new run clears the saved copy at once (A-26), so a failed one leaves none. -->
      <UiBanner
        v-if="validated && confirming"
        tone="warning"
        title="Yeniden üretirseniz elle düzenlediğiniz mesajlar silinir."
      >
        <p>Yeni mesajlar yazılır. Kontrolden geçmezlerse kayıtlı mesaj kalmaz.</p>
      </UiBanner>
      <div class="content-actions">
        <template v-if="fail">
          <UiButton v-if="fail.primary" variant="primary" @click="act(fail.primary)">{{
            ACTION_LABELS[fail.primary]
          }}</UiButton>
          <UiButton v-if="fail.secondary" @click="act(fail.secondary)">{{
            ACTION_LABELS[fail.secondary]
          }}</UiButton>
        </template>
        <template v-else-if="validated && confirming">
          <UiButton variant="primary" @click="regenerate">Yine de yeniden üret</UiButton>
          <UiButton @click="confirming = false">Vazgeç</UiButton>
        </template>
        <template v-else-if="validated">
          <UiButton variant="primary" @click="emit('approve')">Onaya geç</UiButton>
          <UiButton icon="refresh-cw" @click="regenerate">Yeniden üret</UiButton>
        </template>
        <UiButton v-else-if="!loading" variant="primary" @click="generate">{{
          state.kind === 'idle' ? 'Mesajları üret' : 'Yeniden üret'
        }}</UiButton>
      </div>
      <p v-if="validated && !confirming" class="t-sm t-muted content-warning">
        {{
          isEdited
            ? 'Yeniden üretirseniz elle düzenlediğiniz mesajlar silinir. Silinmeden önce size sorulur.'
            : 'Yeniden üretirseniz kayıtlı mesajlar silinir. Yeni mesajlar kontrolden geçmezse hiç mesaj kalmaz.'
        }}
      </p>
    </div>
  </div>
</template>

<style scoped>
.content-editor {
  display: grid;
  gap: var(--space-8);
}

.content-status-block,
.content-actions-block {
  display: grid;
  gap: var(--space-2);
}

/* The skeleton keeps the messages' rhythm: the intro, then the two boxes. */
.content-loading {
  display: grid;
  gap: var(--space-8);
}

.content-loading-message {
  display: grid;
  gap: var(--space-3);
}

.content-status {
  align-items: baseline;
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1) var(--space-3);
}

.content-intro,
.content-warning {
  max-width: var(--measure);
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
