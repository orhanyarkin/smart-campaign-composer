<script setup lang="ts">
// The campaign walk (SPEC §4.1). Without an id it is the brief form of a new campaign.
// With one it is two columns (D-11): the brief, and from the content step on a short
// audience summary, in a narrow reference column on the left, so the marketer can check
// the copy against them; the current step's work on the right. The steps on top are
// progress, not tabs (Tezgah): what is done is checked, what comes later is closed.
import { computed, onScopeDispose, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  ApiError,
  createCampaign,
  getCampaign,
  MAX_BRIEF_RUNES,
  newIdempotencyKey,
  runeCount,
  updateBrief,
  type Campaign,
} from '../api/campaigns'
import AudiencePanel from '../components/AudiencePanel.vue'
import AudienceSummary from '../components/AudienceSummary.vue'
import ContentEditor from '../components/ContentEditor.vue'
import UiBanner from '../components/ui/UiBanner.vue'
import UiButton from '../components/ui/UiButton.vue'
import UiField from '../components/ui/UiField.vue'
import UiSection from '../components/ui/UiSection.vue'
import UiSteps, { type Step } from '../components/ui/UiSteps.vue'

const { id } = defineProps<{ id?: string }>()
const router = useRouter()

const campaign = shallowRef<Campaign | null>(null)
// The step on the right: the audience until it is ready, then the content; the reference
// column's "Değiştir" goes back to the audience. Approval comes in slice 4.
const step = shallowRef<'audience' | 'content' | 'approval'>('audience')
// Bumped by every audience run, so the content step starts over for a new audience.
const audienceRun = shallowRef(0)
const loadError = shallowRef('')
const editing = shallowRef(false)
const draft = shallowRef('')
const saveError = shallowRef('')
const saving = shallowRef(false)
// One key per form, so a double submit or a retry makes one campaign (A-37).
let idempotencyKey = newIdempotencyKey()
// Another text is another submission: a new key, so an answer lost after a create can
// never pin later, edited briefs to idempotency_key_reused.
watch(draft, () => {
  idempotencyKey = newIdempotencyKey()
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
      step.value = campaign.value.status === 'draft' ? 'audience' : 'content'
    } catch (error) {
      if (!request.signal.aborted) {
        loadError.value = error instanceof ApiError ? error.message : 'Kampanya yüklenemedi.'
      }
    }
  },
  { immediate: true },
)
onScopeDispose(() => loading?.abort())

const runes = computed(() => runeCount(draft.value.trim()))
const briefInvalid = computed(() => runes.value === 0 || runes.value > MAX_BRIEF_RUNES)

async function save() {
  saveError.value = ''
  if (briefInvalid.value) {
    saveError.value = `Brief 1 ile ${MAX_BRIEF_RUNES} karakter arasında olmalı.`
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
    step.value = campaign.value.status === 'draft' ? 'audience' : 'content'
  } catch (error) {
    loadError.value = error instanceof ApiError ? error.message : 'Kampanya yüklenemedi.'
  }
}

const steps = computed<Step[]>(() => {
  const c = campaign.value
  const open = c !== null && !editing.value
  const audienceDone = c !== null && c.status !== 'draft'
  const contentDone = c?.status === 'content_ready'
  const at = (s: typeof step.value) => open && step.value === s
  return [
    { name: 'Brief', state: open ? 'done' : 'current' },
    { name: 'Kitle', state: at('audience') ? 'current' : audienceDone ? 'done' : 'upcoming' },
    {
      name: 'İçerik',
      state: at('content') ? 'current' : contentDone && at('approval') ? 'done' : 'upcoming',
    },
    { name: 'Onay', state: at('approval') ? 'current' : 'upcoming' },
    { name: 'Gönderim', state: 'upcoming' },
  ]
})
</script>

<template>
  <div class="campaign-view">
    <UiSteps :steps="steps" />
    <h1 class="t-h1">{{ id ? 'Kampanya' : 'Yeni kampanya' }}</h1>

    <UiBanner v-if="loadError" tone="danger" :title="loadError">
      <p><RouterLink to="/">Yeni bir kampanya başlatın.</RouterLink></p>
    </UiBanner>

    <form v-else-if="editing" class="campaign-brief-form" novalidate @submit.prevent="save">
      <UiField
        v-model="draft"
        label="Kampanya brief'i"
        hint="Kimlere, hangi kanaldan, ne söylemek istediğinizi yazın. Kitleyi bir sonraki adımda Claude çıkarır."
        :error="saveError"
        multiline
        :rows="6"
      >
        <template #meta>{{ runes }} / {{ MAX_BRIEF_RUNES }}</template>
      </UiField>
      <p v-if="campaign" class="t-sm t-muted">
        Brief değişince kitle kuralı ve mesajlar silinir, kampanya taslağa döner.
      </p>
      <div class="campaign-actions">
        <UiButton type="submit" variant="primary" :disabled="saving">
          {{ campaign ? "Brief'i kaydet" : 'Kaydet ve kitleye geç' }}
        </UiButton>
        <UiButton v-if="campaign" variant="ghost" @click="editing = false">Vazgeç</UiButton>
      </div>
    </form>

    <div v-else-if="campaign" class="campaign-layout">
      <aside class="campaign-reference" aria-label="Brief ve kitle">
        <UiSection title="Brief">
          <template #actions>
            <UiButton variant="ghost" @click="startEditing">Düzenle</UiButton>
          </template>
          <p class="t-body campaign-brief">{{ campaign.brief }}</p>
        </UiSection>
        <UiSection v-if="step !== 'audience' && campaign.status !== 'draft'" title="Kitle">
          <template #actions>
            <UiButton variant="ghost" @click="step = 'audience'">Değiştir</UiButton>
          </template>
          <AudienceSummary
            :key="`${campaign.brief_revision}-${audienceRun}`"
            :campaign-id="campaign.id"
          />
        </UiSection>
      </aside>

      <div class="campaign-work">
        <UiSection v-if="step === 'audience'" title="Kitle">
          <AudiencePanel
            :key="campaign.brief_revision"
            :campaign-id="campaign.id"
            :stage-seconds="campaign.audience_stage_seconds"
            :has-rule="campaign.rule !== null"
            @updated="(c) => ((campaign = c), audienceRun++)"
            @edit-brief="startEditing"
          />
          <div v-if="campaign.status !== 'draft'" class="campaign-actions">
            <UiButton variant="primary" @click="step = 'content'">Mesajlara geç</UiButton>
          </div>
        </UiSection>
        <UiSection v-else-if="step === 'content'" title="Mesajlar">
          <ContentEditor
            :key="`${campaign.brief_revision}-${audienceRun}`"
            :campaign-id="campaign.id"
            :stage-seconds="campaign.audience_stage_seconds"
            :has-content="campaign.content !== null"
            @updated="campaign = $event"
            @edit-brief="startEditing"
            @reload="reload"
            @approve="step = 'approval'"
          />
        </UiSection>
        <UiSection v-else title="Onay">
          <p class="t-body campaign-brief">
            Mesajlar doğrulandı ve kaydedildi. Onay adımı bir sonraki sürümde eklenecek.
          </p>
          <div class="campaign-actions">
            <UiButton @click="step = 'content'">Mesajlara dön</UiButton>
          </div>
        </UiSection>
      </div>
    </div>

    <p v-else class="t-sm t-muted" aria-live="polite">Kampanya yükleniyor…</p>
  </div>
</template>

<style scoped>
.campaign-view {
  display: grid;
  gap: var(--space-8);
}

.campaign-brief-form {
  display: grid;
  gap: var(--space-4);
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

@media (max-width: 64rem) {
  .campaign-layout {
    gap: var(--space-8);
    grid-template-columns: minmax(0, 1fr);
  }

  .campaign-reference {
    position: static;
  }
}

.campaign-actions {
  display: flex;
  gap: var(--space-3);
}
</style>
