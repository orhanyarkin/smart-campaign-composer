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
// The step on the right: the audience until it is ready, then the messages; the
// reference column's "Düzenle" goes back to the audience. Approval comes in slice 4.
const step = shallowRef<'audience' | 'content' | 'approval'>('audience')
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
    step.value = campaign.value.status === 'draft' ? 'audience' : 'content'
  } catch (error) {
    loadError.value = error instanceof ApiError ? error.message : 'Kampanya yüklenemedi.'
  }
}

const STEP_TITLES = { audience: 'Kitle', content: 'Mesajlar', approval: 'Onay' } as const

const title = computed(() => {
  if (!id) {
    return 'Yeni kampanya'
  }
  if (editing.value) {
    return 'Brief'
  }
  return campaign.value ? STEP_TITLES[step.value] : 'Kampanya'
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
  const contentDone = c?.status === 'content_ready'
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
    { name: 'Onay', state: at('approval') ? 'current' : 'upcoming' },
    { name: 'Gönderim', state: 'upcoming' },
  ]
})

// The brief is long enough to need "Tamamını göster" in two lines on a phone.
const longBrief = computed(() => runeCount(campaign.value?.brief ?? '') > 90)
</script>

<template>
  <div class="campaign-view">
    <UiSteps :steps="steps" />
    <h1 class="t-h1">{{ title }}</h1>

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
          <template #actions>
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
          <template #actions>
            <UiButton variant="link" @click="step = 'audience'">Kitleye dön</UiButton>
          </template>
          <AudienceSummary
            :key="`${campaign.brief_revision}-${audienceRun}`"
            :campaign-id="campaign.id"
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
          @updated="campaign = $event"
          @edit-brief="startEditing"
          @reload="reload"
          @approve="step = 'approval'"
        />
        <template v-else>
          <p class="t-body campaign-note">
            Mesajlar kontrolden geçti ve kaydedildi. Onay adımı henüz hazır değil; hiçbir şey
            onaylanmadı ve gönderilmedi.
          </p>
          <div class="campaign-actions">
            <UiButton @click="step = 'content'">Mesajlara dön</UiButton>
          </div>
        </template>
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
  gap: var(--space-6);
  max-width: var(--measure);
}

.campaign-brief {
  max-width: var(--measure);
  white-space: pre-wrap;
}

.campaign-note {
  max-width: var(--measure);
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
    gap: var(--space-8);
    grid-template-columns: minmax(0, 1fr);
  }

  .campaign-reference {
    gap: var(--space-6);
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
