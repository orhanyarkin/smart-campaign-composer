<script setup lang="ts">
// The campaign walk (SPEC §4.1). Without an id it is the brief form of a new campaign;
// with one it shows the brief and the audience step. The steps on top are progress, not
// tabs (Tezgah): what is done is checked, what comes later is closed.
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
import UiBanner from '../components/ui/UiBanner.vue'
import UiButton from '../components/ui/UiButton.vue'
import UiField from '../components/ui/UiField.vue'
import UiSection from '../components/ui/UiSection.vue'
import UiSteps, { type Step } from '../components/ui/UiSteps.vue'

const { id } = defineProps<{ id?: string }>()
const router = useRouter()

const campaign = shallowRef<Campaign | null>(null)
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

const steps = computed<Step[]>(() => {
  const c = campaign.value
  const audienceDone = c !== null && c.status !== 'draft'
  return [
    { name: 'Brief', state: c && !editing.value ? 'done' : 'current' },
    { name: 'Kitle', state: audienceDone ? 'done' : c && !editing.value ? 'current' : 'upcoming' },
    { name: 'İçerik', state: audienceDone ? 'current' : 'upcoming' },
    { name: 'Onay', state: 'upcoming' },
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
        Brief değişince kitle kuralı silinir ve kampanya taslağa döner.
      </p>
      <div class="campaign-actions">
        <UiButton type="submit" variant="primary" :disabled="saving">
          {{ campaign ? "Brief'i kaydet" : 'Kaydet ve kitleye geç' }}
        </UiButton>
        <UiButton v-if="campaign" variant="ghost" @click="editing = false">Vazgeç</UiButton>
      </div>
    </form>

    <template v-else-if="campaign">
      <UiSection title="Brief">
        <template #actions>
          <UiButton variant="ghost" @click="startEditing">Düzenle</UiButton>
        </template>
        <p class="t-body campaign-brief">{{ campaign.brief }}</p>
      </UiSection>
      <UiSection title="Kitle">
        <AudiencePanel
          :key="campaign.brief_revision"
          :campaign-id="campaign.id"
          :stage-seconds="campaign.audience_stage_seconds"
          :has-rule="campaign.rule !== null"
          @updated="campaign = $event"
          @edit-brief="startEditing"
        />
      </UiSection>
    </template>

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

.campaign-actions {
  display: flex;
  gap: var(--space-3);
}
</style>
