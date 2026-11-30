<script setup lang="ts">
// The two messages as the recipient gets them (FR-CNT-13), SMS above email (D-11), for
// the content step and the approval step alike.
//
// - Once the copy is checked, a switch above them renders both for the audience's
//   longest name or for a recipient without a name (the fallback), so the marketer reads
//   both (the user's decision 1A). The SMS cost always counts the worst case, and says so.
// - The cost of the SMS sits right under its box: how many messages, and why when the
//   marketer's own characters cause it; the lengths are in "SMS ayrıntıları" (FR-CNT-10).
// - With `edit`, each message has "Düzenle", which turns its box into the edit field in
//   place (MessageEdit, decision 2A); one message at a time.
// - While text streams the boxes show the longest name and no switch; a rejected draft is
//   dimmed and says it will not be used, so muted text keeps one meaning (ui-taste).
import { computed, nextTick, shallowRef, useTemplateRef, watch } from 'vue'
import {
  CHANNELS,
  type Campaign,
  type Channel,
  type ContentCopy,
  type ContentField,
  type RenderContext,
} from '../api/campaigns'
import {
  LIMITS,
  segments,
  smsCost,
  smsCostReasons,
  worstLength,
  worstName,
} from '../composables/useLimits'
import ContentPreview from './ContentPreview.vue'
import MessageEdit from './MessageEdit.vue'
import UiButton from './ui/UiButton.vue'
import UiDetails from './ui/UiDetails.vue'
import UiSegmented from './ui/UiSegmented.vue'

export interface MessageEditing {
  campaignId: string
  copy: ContentCopy
  contentHash: string
}

const {
  texts,
  renderContext,
  mode,
  edited = false,
  channels = CHANNELS,
  edit = null,
  open = null,
  level = 2,
  linksFinal = false,
} = defineProps<{
  texts: Record<ContentField, string>
  renderContext: RenderContext
  /** running: text streams in; rejected: a draft being rewritten; checked: usable copy. */
  mode: 'running' | 'rejected' | 'checked'
  /** The marketer edited the copy after it was generated. */
  edited?: boolean
  /** The channels to show; the approval step shows the selected ones. */
  channels?: readonly Channel[]
  /** Makes the messages editable. */
  edit?: MessageEditing | null
  /** A message whose edit opens at once, with why. */
  open?: { channel: Channel; notice: string } | null
  /** The heading level of the messages: 3 inside a titled section of the page. */
  level?: 2 | 3
  /** The links are the campaign's own (after approval), not samples. */
  linksFinal?: boolean
}>()
const emit = defineEmits<{
  saved: [campaign: Campaign]
  conflict: [campaign: Campaign, code: string]
  editing: [open: boolean]
}>()

const checked = computed(() => mode === 'checked')
const heading = computed(() => (level === 3 ? 'h3' : 'h2'))

type Recipient = 'longest' | 'fallback'
// The switch is offered when the audience has names; without one, everyone gets the
// fallback.
const hasNames = computed(() => renderContext.longest_name !== '')
// It starts on the name every count is made with: the longest name, or the fallback when
// that is longer.
const recipient = shallowRef<Recipient>(
  worstName(renderContext) === renderContext.longest_name ? 'longest' : 'fallback',
)
const RECIPIENTS = [
  { value: 'longest', label: 'En uzun isimle' },
  { value: 'fallback', label: 'Adı kayıtlı olmayana' },
] as const

/** The name the boxes show; while text streams, the one every count is made with. */
const name = computed(() => {
  if (!checked.value) {
    return worstName(renderContext)
  }
  return recipient.value === 'fallback' || !hasNames.value
    ? renderContext.fallback
    : renderContext.longest_name
})

const legend = computed(() =>
  name.value === renderContext.longest_name && hasNames.value
    ? `Örnek alıcı: ${name.value}, kitledeki en uzun isim.`
    : `Örnek alıcı: adı kayıtlı olmayan bir kişi. Ona "${renderContext.fallback}" diye hitap edilir.`,
)

// What the marks mean: the name changes per person; the link is one per campaign, made
// at approval, so before it the link is a placeholder of the same length (the
// reviewer's U16).
const marks = computed(() =>
  linksFinal
    ? 'Altı çizili yerleri uygulama doldurur: isim kişiye göre değişir, bağlantı kampanyanındır. Gri metin otomatik eklenir.'
    : 'Altı çizili yerleri uygulama doldurur: isim kişiye göre değişir, bağlantı onayda oluşturulur. Gri metin otomatik eklenir.',
)

const preview = computed(() => {
  const partial = mode === 'running'
  return {
    sms: segments('sms.body', texts['sms.body'], renderContext, partial, name.value),
    subject: segments('email.subject', texts['email.subject'], renderContext, partial, name.value),
    email: segments('email.body', texts['email.body'], renderContext, partial, name.value),
  }
})

const number = new Intl.NumberFormat('tr-TR')

// How the SMS goes out and why, for the checked copy only: while Claude writes, the
// count would change with every word (FR-CNT-10).
const sms = computed(() => {
  if (!checked.value) {
    return null
  }
  const cost = smsCost(texts['sms.body'], renderContext)
  return {
    parts: cost.parts,
    sentence: `En uzun isimle ${number.format(cost.parts)} SMS olarak gidecek.`,
    // The marketer's own characters are said at once; the letters of the language wait in
    // the details.
    ownReasons: cost.outside.length > 0 ? smsCostReasons(cost) : [],
    reasons: cost.outside.length > 0 ? [] : smsCostReasons(cost),
    length: `En uzun isimle ${number.format(cost.length)} karakter, sınır ${number.format(LIMITS['sms.body'])}.`,
  }
})

const email = computed(() => {
  if (!checked.value) {
    return null
  }
  const subject = worstLength('email.subject', texts['email.subject'], renderContext)
  const body = worstLength('email.body', texts['email.body'], renderContext)
  return {
    subject: `Konu en uzun isimle ${number.format(subject)} karakter, sınır ${number.format(LIMITS['email.subject'])}.`,
    body: `Metin, bağlantı ve yasal metinle ${number.format(body)} karakter, sınır ${number.format(LIMITS['email.body'])}.`,
  }
})

// One message is edited at a time; its box is the edit field meanwhile.
const editing = shallowRef<Channel | null>(open?.channel ?? null)
const notice = shallowRef(open?.notice ?? '')
watch(editing, (v) => emit('editing', v !== null), { immediate: true })

const smsEditButton = useTemplateRef<InstanceType<typeof UiButton>>('smsEdit')
const emailEditButton = useTemplateRef<InstanceType<typeof UiButton>>('emailEdit')

/** Closes the edit and gives the focus back to its "Düzenle". */
async function close() {
  const was = editing.value
  editing.value = null
  notice.value = ''
  await nextTick()
  const button = was === 'sms' ? smsEditButton.value : emailEditButton.value
  ;(button?.$el as HTMLElement | undefined)?.focus()
}

async function onSaved(campaign: Campaign) {
  emit('saved', campaign)
  await close()
}

function onConflict(campaign: Campaign, code: string) {
  editing.value = null
  notice.value = ''
  emit('conflict', campaign, code)
}

const canEdit = computed(() => checked.value && edit !== null && editing.value === null)
const show = (ch: Channel) => channels.includes(ch)
</script>

<template>
  <div class="content-messages">
    <!-- Once per section, plainly: the messages are written by AI. No model or assistant
         name (ui-taste "Writing for the marketer"). -->
    <div class="content-about">
      <p class="t-label t-muted content-origin">
        {{ edited ? 'Yapay zekâ ile hazırlandı, elle düzenlendi' : 'Yapay zekâ ile hazırlandı' }}
      </p>
      <UiSegmented
        v-if="checked && hasNames && editing === null"
        v-model="recipient"
        label="Örnek alıcı"
        :options="RECIPIENTS"
      />
      <!-- The legend explains the marks of usable copy; a rejected draft says what it is
           in words instead, so muted text keeps one meaning (added by the app). -->
      <p v-if="mode !== 'rejected'" class="t-sm t-muted content-legend">{{ legend }} {{ marks }}</p>
    </div>

    <section v-if="show('sms')" class="content-message" aria-label="SMS">
      <div class="content-message-head">
        <component :is="heading" class="t-h2">SMS</component>
        <p v-if="mode === 'rejected'" class="t-sm t-muted">Bu taslak kullanılmayacak.</p>
        <UiButton
          v-else-if="canEdit"
          ref="smsEdit"
          variant="link"
          class="t-sm"
          @click="editing = 'sms'"
          >Düzenle</UiButton
        >
      </div>
      <Transition name="message-swap" mode="out-in">
        <MessageEdit
          v-if="editing === 'sms' && edit"
          channel="sms"
          :campaign-id="edit.campaignId"
          :copy="edit.copy"
          :content-hash="edit.contentHash"
          :render-context="renderContext"
          :notice="notice"
          @saved="onSaved"
          @cancel="close"
          @conflict="onConflict"
        />
        <div v-else class="content-message-view">
          <ContentPreview :body="preview.sms" :dimmed="mode === 'rejected'" />
          <template v-if="sms">
            <div class="content-cost-block">
              <p
                class="t-sm t-num"
                :class="sms.parts > 1 ? 'content-cost' : 't-muted'"
                data-testid="sms-parts"
              >
                {{ sms.sentence }}
              </p>
              <p v-for="reason in sms.ownReasons" :key="reason" class="t-sm">{{ reason }}</p>
            </div>
            <UiDetails summary="SMS ayrıntıları">
              <p class="t-num">{{ sms.length }}</p>
              <p v-for="reason in sms.reasons" :key="reason">
                {{ reason }} Daha kısa isimli kişilere daha az SMS gidebilir.
              </p>
              <p>Bağlantı ve yasal metin otomatik eklenir ve sayıma dahildir.</p>
            </UiDetails>
          </template>
        </div>
      </Transition>
    </section>

    <section v-if="show('email')" class="content-message" aria-label="E-posta">
      <div class="content-message-head">
        <component :is="heading" class="t-h2">E-posta</component>
        <p v-if="mode === 'rejected'" class="t-sm t-muted">Bu taslak kullanılmayacak.</p>
        <UiButton
          v-else-if="canEdit"
          ref="emailEdit"
          variant="link"
          class="t-sm"
          @click="editing = 'email'"
          >Düzenle</UiButton
        >
      </div>
      <Transition name="message-swap" mode="out-in">
        <MessageEdit
          v-if="editing === 'email' && edit"
          channel="email"
          :campaign-id="edit.campaignId"
          :copy="edit.copy"
          :content-hash="edit.contentHash"
          :render-context="renderContext"
          :notice="notice"
          @saved="onSaved"
          @cancel="close"
          @conflict="onConflict"
        />
        <div v-else class="content-message-view">
          <ContentPreview
            :subject="preview.subject"
            :body="preview.email"
            :dimmed="mode === 'rejected'"
            :reserve="mode === 'running'"
          />
          <UiDetails v-if="email" summary="E-posta ayrıntıları">
            <p class="t-num">{{ email.subject }}</p>
            <p class="t-num">{{ email.body }}</p>
          </UiDetails>
        </div>
      </Transition>
    </section>
  </div>
</template>

<style scoped>
.content-messages {
  display: grid;
  gap: var(--space-8);
}

.content-about,
.content-message,
.content-message-view,
.content-cost-block {
  display: grid;
  gap: var(--space-2);
}

.content-about {
  justify-items: start;
}

.content-legend {
  max-width: var(--measure);
}

.content-message-head {
  align-items: baseline;
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1) var(--space-4);
  justify-content: space-between;
  max-width: var(--measure);
}

.content-cost-block {
  gap: var(--space-1);
  max-width: var(--measure);
}

/* The box and its edit field swap with a short fade (ui-taste "Waiting"). */
.message-swap-enter-active,
.message-swap-leave-active {
  transition: opacity var(--dur-base) var(--ease-out);
}

.message-swap-enter-from,
.message-swap-leave-to {
  opacity: 0;
}

.content-cost {
  color: var(--text);
  font-weight: var(--font-weight-medium);
}
</style>
