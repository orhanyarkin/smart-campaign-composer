<script setup lang="ts">
// The edit field of one message (FR-CNT-11, the user's decision 2A): it takes the place
// of the message's box, so the template and its preview are never on screen together
// (ui-taste). The raw text shows {{first_name}} and {{campaign_url}}, which only an edit
// field may show, with one hint saying what they become.
//
// The cost follows the typing, right under the field and not in "Ayrıntılar"
// (FR-CNT-10): how many SMS it goes out as for the longest name, why, the characters
// that cause it, and what it would be without them. A circumflex or an emoji is the
// marketer's to write; cost never blocks a save, the limits do, and the backend checks
// every save again (the same checks as generation, rule A aside).
//
// The save names the copy it was based on. A 422 puts each problem under its field in
// the marketer's words; a 409 hands the current campaign to the parent, which shows it.
import { computed, onMounted, shallowRef, useTemplateRef } from 'vue'
import {
  ApiError,
  editContent,
  type Campaign,
  type ContentCopy,
  type ContentField,
  type RenderContext,
} from '../api/campaigns'
import { editProblemSentence, type FieldProblem } from '../api/problems'
import { LIMITS, smsCost, smsCostReasons, worstLength } from '../composables/useLimits'
import UiBanner from './ui/UiBanner.vue'
import UiButton from './ui/UiButton.vue'
import UiField from './ui/UiField.vue'

const {
  channel,
  campaignId,
  copy,
  contentHash,
  renderContext,
  notice = '',
} = defineProps<{
  channel: 'sms' | 'email'
  campaignId: string
  /** The current copy; the other message is saved as it is. */
  copy: ContentCopy
  contentHash: string
  renderContext: RenderContext
  /** Why the edit opened by itself, such as an approval the copy no longer fits. */
  notice?: string
}>()
const emit = defineEmits<{
  saved: [campaign: Campaign]
  cancel: []
  /** The copy changed meanwhile (content_changed) or was approved (campaign_approved). */
  conflict: [campaign: Campaign, code: string]
}>()

const smsBody = shallowRef(copy.sms.body)
const subject = shallowRef(copy.email.subject)
const emailBody = shallowRef(copy.email.body)
const saving = shallowRef(false)
const problems = shallowRef<FieldProblem[]>([])
const error = shallowRef('')

const number = new Intl.NumberFormat('tr-TR')

const HINT_BODY =
  '{{first_name}} alıcının adıyla, {{campaign_url}} kampanya bağlantısıyla değişir. Yasal metin gönderilirken otomatik eklenir.'

function fieldError(field: ContentField): string {
  return problems.value
    .filter((p) => p.field === field)
    .map(editProblemSentence)
    .join(' ')
}

/** A worst-case length against its limit, and by how much to shorten when over. */
function lengthLine(what: string, field: ContentField, text: string) {
  const length = worstLength(field, text, renderContext)
  const limit = LIMITS[field]
  const over = length > limit
  return {
    over,
    text: over
      ? `${what} ${number.format(length)} karakter; sınır ${number.format(limit)}, ${number.format(length - limit)} karakter kısaltın.`
      : `${what} ${number.format(length)} karakter, sınır ${number.format(limit)}.`,
  }
}

const sms = computed(() => {
  const cost = smsCost(smsBody.value, renderContext)
  return {
    parts: cost.parts,
    sentence: `En uzun isimle ${number.format(cost.parts)} SMS olarak gidecek.`,
    reasons: smsCostReasons(cost),
    length: lengthLine('En uzun isimle', 'sms.body', smsBody.value),
  }
})

const email = computed(() => ({
  subject: lengthLine('Konu en uzun isimle', 'email.subject', subject.value),
  body: lengthLine('Metin, bağlantı ve yasal metinle', 'email.body', emailBody.value),
}))

const changed = computed(() =>
  channel === 'sms'
    ? smsBody.value !== copy.sms.body
    : subject.value !== copy.email.subject || emailBody.value !== copy.email.body,
)

async function save() {
  problems.value = []
  error.value = ''
  if (!changed.value) {
    emit('cancel')
    return
  }
  const next: ContentCopy =
    channel === 'sms'
      ? { sms: { body: smsBody.value }, email: copy.email }
      : { sms: copy.sms, email: { subject: subject.value, body: emailBody.value } }
  saving.value = true
  try {
    emit('saved', await editContent(campaignId, contentHash, next))
  } catch (e) {
    if (e instanceof ApiError && e.code === 'invalid_content' && Array.isArray(e.details.errors)) {
      problems.value = e.details.errors as FieldProblem[]
    } else if (
      e instanceof ApiError &&
      (e.code === 'content_changed' || e.code === 'campaign_approved') &&
      e.details.campaign
    ) {
      emit('conflict', e.details.campaign as Campaign, e.code)
    } else {
      error.value = e instanceof ApiError ? e.message : 'Değişiklik kaydedilemedi. Yeniden deneyin.'
    }
  } finally {
    saving.value = false
  }
}

// The field takes the focus when it opens, where the box was.
const root = useTemplateRef<HTMLElement>('root')
onMounted(() => root.value?.querySelector<HTMLElement>('textarea, input')?.focus())
</script>

<template>
  <form ref="root" class="message-edit" novalidate @submit.prevent="save">
    <UiBanner v-if="notice" tone="warning" :title="notice" />

    <template v-if="channel === 'sms'">
      <UiField
        v-model="smsBody"
        label="SMS metni"
        :hint="HINT_BODY"
        :error="fieldError('sms.body')"
        multiline
        :rows="4"
      />
      <div class="message-edit-cost" data-testid="sms-cost">
        <p class="t-sm t-num" :class="sms.parts > 1 ? 'message-edit-strong' : 't-muted'">
          {{ sms.sentence }}
        </p>
        <p v-for="reason in sms.reasons" :key="reason" class="t-sm">{{ reason }}</p>
        <p
          class="t-sm t-num"
          :class="sms.length.over ? 'message-edit-over' : 't-muted'"
          data-testid="sms-length"
        >
          {{ sms.length.text }}
        </p>
      </div>
    </template>

    <template v-else>
      <UiField
        v-model="subject"
        label="E-posta konusu"
        hint="{{first_name}} alıcının adıyla değişir."
        :error="fieldError('email.subject')"
      />
      <p class="t-sm t-num" :class="email.subject.over ? 'message-edit-over' : 't-muted'">
        {{ email.subject.text }}
      </p>
      <UiField
        v-model="emailBody"
        label="E-posta metni"
        :hint="HINT_BODY"
        :error="fieldError('email.body')"
        multiline
        :rows="10"
      />
      <p class="t-sm t-num" :class="email.body.over ? 'message-edit-over' : 't-muted'">
        {{ email.body.text }}
      </p>
    </template>

    <p v-if="error" class="t-sm message-edit-over" role="alert">{{ error }}</p>
    <div class="message-edit-actions">
      <UiButton type="submit" variant="primary" :disabled="saving">
        {{ saving ? 'Kaydediliyor…' : 'Kaydet' }}
      </UiButton>
      <UiButton :disabled="saving" @click="emit('cancel')">Vazgeç</UiButton>
    </div>
  </form>
</template>

<style scoped>
.message-edit {
  display: grid;
  gap: var(--space-3);
  max-width: var(--measure);
}

.message-edit-cost {
  display: grid;
  gap: var(--space-1);
}

.message-edit-strong {
  color: var(--text);
  font-weight: var(--font-weight-medium);
}

/* Over a limit: the marketer has to shorten it before it can be saved. */
.message-edit-over {
  color: var(--danger);
}

.message-edit-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
}
</style>
