<script setup lang="ts">
// The campaign walk (SPEC §4.1). Without an id it is the brief form of a new campaign.
// With one it is two columns (D-11): the brief, and from the content step on a short
// audience summary, in a narrow reference column on the left, so the marketer can check
// the copy against them; the current step's work on the right. The steps on top are
// progress, not tabs (Tezgah): what is done is checked, what comes later is closed.
//
// The page title names the step, above both columns. The reference column recedes
// (small muted labels; the audience summary small), so the work column carries the page.
// The brief stays at body size: the marketer checks the numbers in the copy against it;
// on a phone it is compact, the brief in two lines, so the work starts on the first
// screen (ui-taste "Hierarchy, spacing and alignment").
//
// From approval on nothing approved can change (FR-APR-01): the page opens on the
// approval step, and the links that would edit the brief or go back to the audience are
// gone.
import { computed, nextTick, onScopeDispose, shallowRef, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  ApiError,
  createCampaign,
  getCampaign,
  isApproved,
  MAX_BRIEF_RUNES,
  newIdempotencyKey,
  runeCount,
  updateBrief,
  type Campaign,
  type Channel,
} from '../api/campaigns'
import ApprovalPanel from '../components/ApprovalPanel.vue'
import AudiencePanel from '../components/AudiencePanel.vue'
import AudienceSummary from '../components/AudienceSummary.vue'
import ContentEditor from '../components/ContentEditor.vue'
import ContentOrigin from '../components/ContentOrigin.vue'
import UiBanner from '../components/ui/UiBanner.vue'
import UiButton from '../components/ui/UiButton.vue'
import UiField from '../components/ui/UiField.vue'
import UiSection from '../components/ui/UiSection.vue'
import UiSkeleton from '../components/ui/UiSkeleton.vue'
import UiSteps, { type Step } from '../components/ui/UiSteps.vue'

const { id } = defineProps<{ id?: string }>()
const router = useRouter()

const campaign = shallowRef<Campaign | null>(null)
// The step on the right: the audience until it is ready, then the messages, then the
// approval; the reference column's "Kitleye dön" goes back to the audience.
const step = shallowRef<'audience' | 'content' | 'approval'>('audience')
// A message whose edit the content step opens at once: the approval found that it no
// longer fits the frozen audience (decision 3A).
const openEdit = shallowRef<{ channel: Channel; notice: string } | null>(null)

/** The step a campaign opens on, as it is now. */
function stepFor(c: Campaign): typeof step.value {
  if (c.status === 'draft') {
    return 'audience'
  }
  return isApproved(c) ? 'approval' : 'content'
}
// Bumped by every audience run, so the content step starts over for a new audience.
const audienceRun = shallowRef(0)
const loadError = shallowRef('')
const editing = shallowRef(false)
const draft = shallowRef('')
const saveError = shallowRef('')
const saving = shallowRef(false)
// On a phone the brief shows two lines until the marketer opens it.
const briefOpen = shallowRef(false)
// One key per form, so a double submit or a retry makes one campaign (A-37).
let idempotencyKey = newIdempotencyKey()
// Another text is another submission: a new key, so an answer lost after a create can
// never pin later, edited briefs to idempotency_key_reused. An error about the old text
// goes with it, so a corrected brief never sits under a stale message.
watch(draft, () => {
  idempotencyKey = newIdempotencyKey()
  saveError.value = ''
})

let loading: AbortController | undefined
watch(
  () => id,
  async (next) => {
    loading?.abort()
    campaign.value = null
    loadError.value = ''
    editing.value = !next
    draft.value = ''
    if (!next) {
      return
    }
    const request = new AbortController()
    loading = request
    try {
      campaign.value = await getCampaign(next, request.signal)
      step.value = stepFor(campaign.value)
    } catch (error) {
      if (!request.signal.aborted) {
        loadError.value = error instanceof ApiError ? error.message : 'Kampanya yüklenemedi.'
      }
    }
  },
  { immediate: true },
)
onScopeDispose(() => loading?.abort())

const number = new Intl.NumberFormat('tr-TR')
const runes = computed(() => runeCount(draft.value.trim()))

async function save() {
  saveError.value = ''
  if (runes.value === 0) {
    saveError.value = "Brief'i yazın."
    return
  }
  if (runes.value > MAX_BRIEF_RUNES) {
    saveError.value = `Brief en fazla ${number.format(MAX_BRIEF_RUNES)} karakter olabilir.`
    return
  }
  saving.value = true
  try {
    if (campaign.value) {
      campaign.value = await updateBrief(campaign.value.id, draft.value)
      editing.value = false
      step.value = 'audience'
    } else {
      const created = await createCampaign(draft.value, idempotencyKey)
      idempotencyKey = newIdempotencyKey()
      await router.push({ name: 'campaign', params: { id: created.id } })
    }
  } catch (error) {
    saveError.value = error instanceof ApiError ? error.message : 'Brief kaydedilemedi.'
  } finally {
    saving.value = false
  }
}

function startEditing() {
  draft.value = campaign.value?.brief ?? ''
  saveError.value = ''
  editing.value = true
}

// The campaign changed elsewhere, for example its brief in another tab: show it as it is
// now, on the step its status opens (FR-CNT-09).
async function reload() {
  if (!campaign.value) {
    return
  }
  try {
    campaign.value = await getCampaign(campaign.value.id)
    openEdit.value = null
    step.value = stepFor(campaign.value)
  } catch (error) {
    loadError.value = error instanceof ApiError ? error.message : 'Kampanya yüklenemedi.'
  }
}

const STEP_TITLES = { audience: 'Kitle', content: 'Mesajlar', approval: 'Onay' } as const

// On the messages step "Yapay zekâ ile hazırlandı" sits beside the title, which names
// the messages (ContentOrigin); ContentEditor says when messages are shown.
const contentOrigin = shallowRef<boolean | null>(null)
const showOrigin = computed(
  () => step.value === 'content' && !editing.value && contentOrigin.value !== null,
)

const title = computed(() => {
  if (!id) {
    return 'Yeni kampanya'
  }
  if (editing.value) {
    return 'Brief'
  }
  if (!campaign.value) {
    return 'Kampanya'
  }
  // Once approved the approval is done and the send is next (the reviewer's U8); the
  // page shows the queued campaign under that step.
  return isApproved(campaign.value) ? 'Gönderim' : STEP_TITLES[step.value]
})

// What saving an edited brief deletes, said before the button (ui-taste "Writing for
// the marketer"): nothing for a draft, the audience, and from the content step on the
// messages too.
const editLoss = computed(() => {
  const c = campaign.value
  if (!c || c.status === 'draft') {
    return null
  }
  return c.content
    ? {
        title: 'Kaydederseniz kitle ve mesajlar silinir.',
        then: 'Sonra kitleyi yeniden çıkarmanız ve mesajları yeniden üretmeniz gerekir.',
      }
    : {
        title: 'Kaydederseniz kitle silinir.',
        then: 'Sonra kitleyi yeniden çıkarmanız gerekir.',
      }
})

const steps = computed<Step[]>(() => {
  const c = campaign.value
  const open = c !== null && !editing.value
  const audienceDone = c !== null && c.status !== 'draft'
  const contentDone = c !== null && (c.status === 'content_ready' || isApproved(c))
  const at = (s: typeof step.value) => open && step.value === s
  return [
    { name: 'Brief', state: open ? 'done' : 'current' },
    {
      name: 'Kitle',
      state: at('audience') ? 'current' : audienceDone ? 'done' : 'upcoming',
    },
    {
      name: 'Mesajlar',
      state: at('content')
        ? 'current'
        : contentDone && (at('approval') || editing.value)
          ? 'done'
          : 'upcoming',
    },
    {
      name: 'Onay',
      state: c !== null && isApproved(c) ? 'done' : at('approval') ? 'current' : 'upcoming',
    },
    { name: 'Gönderim', state: c !== null && isApproved(c) && open ? 'current' : 'upcoming' },
  ]
})

const approved = computed(() => campaign.value !== null && isApproved(campaign.value))

function goTo(next: typeof step.value) {
  openEdit.value = null
  step.value = next
}

// The approval is done and the step is the send now. "Onayla" sat at the bottom of a long
// page, and what tells that it worked ("Onaylandı", "henüz hiçbir şey gönderilmedi")
// is at the top: the title takes the focus, which brings the top of the step into view
// (the ux-reviewer's U1, 07b). No smooth scroll: it is a jump to a new state.
const heading = useTemplateRef<HTMLHeadingElement>('heading')
async function onApproved(next: Campaign) {
  campaign.value = next
  await nextTick()
  window.scrollTo({ top: 0 })
  heading.value?.focus({ preventScroll: true })
}

// The approval found a message too long for the frozen audience: its edit opens.
function editMessage(open: { channel: Channel; notice: string }) {
  openEdit.value = open
  step.value = 'content'
}

// The brief is long enough to need "Tamamını göster" in two lines on a phone.
const longBrief = computed(() => runeCount(campaign.value?.brief ?? '') > 90)
</script>

<template>
  <div class="campaign-view">
    <UiSteps :steps="steps" />
    <div class="campaign-title">
      <h1 ref="heading" class="t-h1" tabindex="-1">{{ title }}</h1>
      <ContentOrigin v-if="showOrigin" :edited="contentOrigin === true" />
    </div>

    <UiBanner v-if="loadError" tone="danger" :title="loadError">
      <p><RouterLink to="/">Yeni bir kampanya başlatın.</RouterLink></p>
    </UiBanner>

    <form v-else-if="editing" class="campaign-brief-form" novalidate @submit.prevent="save">
      <UiField
        v-model="draft"
        label="Kampanya brief'i"
        hint="Kimlere, hangi kanaldan, ne söylemek istediğinizi yazın. Örnek: Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder."
        :error="saveError"
        multiline
        :rows="6"
      >
        <template #meta>{{ number.format(runes) }} / {{ number.format(MAX_BRIEF_RUNES) }}</template>
      </UiField>
      <UiBanner v-if="editLoss" tone="warning" :title="editLoss.title">
        <p>{{ editLoss.then }}</p>
      </UiBanner>
      <div class="campaign-actions">
        <UiButton type="submit" variant="primary" :disabled="saving">
          {{ campaign ? "Brief'i kaydet" : 'Kaydet ve kitleye geç' }}
        </UiButton>
        <UiButton v-if="campaign" @click="editing = false">Vazgeç</UiButton>
      </div>
    </form>

    <div v-else-if="campaign" class="campaign-layout">
      <aside class="campaign-reference" aria-label="Brief ve kitle">
        <UiSection title="Brief" quiet>
          <template v-if="!approved" #actions>
            <UiButton variant="link" @click="startEditing">Düzenle</UiButton>
          </template>
          <!-- v-text, not an interpolation on its own line: the paragraph keeps the
               brief's line breaks, and would keep the template's indentation too. -->
          <p
            class="t-body campaign-brief"
            :class="{ 'campaign-brief--clamped': longBrief && !briefOpen }"
            v-text="campaign.brief"
          />
          <UiButton
            v-if="longBrief"
            variant="link"
            class="campaign-brief-toggle t-sm"
            :aria-expanded="briefOpen ? 'true' : 'false'"
            @click="briefOpen = !briefOpen"
            >{{ briefOpen ? 'Daha az göster' : 'Tamamını göster' }}</UiButton
          >
        </UiSection>
        <UiSection v-if="step !== 'audience' && campaign.status !== 'draft'" title="Kitle" quiet>
          <template v-if="!approved" #actions>
            <UiButton variant="link" @click="goTo('audience')">Kitleye dön</UiButton>
          </template>
          <!-- From the approval step on, the counts are in the work column only, so the
               page never shows two of them (the reviewer's U1). -->
          <AudienceSummary
            :key="`${campaign.brief_revision}-${audienceRun}-${campaign.status}`"
            :campaign-id="campaign.id"
            :with-counts="step !== 'approval'"
          />
        </UiSection>
      </aside>

      <div class="campaign-work">
        <AudiencePanel
          v-if="step === 'audience'"
          :key="campaign.brief_revision"
          :campaign-id="campaign.id"
          :stage-seconds="campaign.audience_stage_seconds"
          :has-rule="campaign.rule !== null"
          :has-content="campaign.content !== null"
          @updated="(c) => ((campaign = c), audienceRun++)"
          @edit-brief="startEditing"
          @next="step = 'content'"
        />
        <ContentEditor
          v-else-if="step === 'content'"
          :key="`${campaign.brief_revision}-${audienceRun}`"
          :campaign-id="campaign.id"
          :stage-seconds="campaign.audience_stage_seconds"
          :has-content="campaign.content !== null"
          :edited="campaign.content_edited"
          :open-edit="openEdit"
          @updated="campaign = $event"
          @edit-brief="startEditing"
          @reload="reload"
          @approve="goTo('approval')"
          @open-spent="openEdit = null"
          @origin="contentOrigin = $event"
        />
        <ApprovalPanel
          v-else
          :key="campaign.content_hash"
          :campaign="campaign"
          @approved="onApproved($event.campaign)"
          @edit-message="editMessage"
          @back="goTo('content')"
          @reload="reload"
        />
      </div>
    </div>

    <UiSkeleton v-else label="Kampanya yükleniyor" :lines="4" />
  </div>
</template>

<style scoped>
.campaign-view {
  display: grid;
  gap: var(--space-8);
}

/* The title and, on the messages step, the label of who wrote them, on one baseline. */
.campaign-title {
  align-items: baseline;
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1) var(--space-4);
}

.campaign-brief-form {
  display: grid;
  gap: var(--space-6);
  max-width: var(--measure);
}

.campaign-brief {
  max-width: var(--measure);
  white-space: pre-wrap;
}

/* One third for the reference, two for the work (D-11). The reference stays in view
   while the work column scrolls. */
.campaign-layout {
  align-items: start;
  display: grid;
  gap: var(--space-12);
  grid-template-columns: minmax(0, 1fr) minmax(0, 2fr);
}

.campaign-reference {
  display: grid;
  gap: var(--space-8);
  max-height: calc(100vh - var(--space-12));
  overflow-y: auto;
  position: sticky;
  top: var(--space-6);
}

.campaign-work {
  display: grid;
  gap: var(--space-8);
  min-width: 0;
}

.campaign-brief-toggle {
  display: none;
  justify-self: start;
}

@media (max-width: 64rem) {
  .campaign-layout {
    gap: var(--space-12);
    grid-template-columns: minmax(0, 1fr);
  }

  .campaign-reference {
    gap: var(--space-8);
    max-height: none;
    position: static;
  }
}

/* On a phone the reference is compact: the brief in two lines until it is opened. */
@media (max-width: 40rem) {
  .campaign-brief--clamped {
    display: -webkit-box;
    overflow: hidden;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
  }

  .campaign-brief-toggle {
    display: inline-flex;
  }
}

.campaign-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
}
</style>
