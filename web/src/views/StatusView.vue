<script setup lang="ts">
import { computed, onMounted, onScopeDispose, shallowRef } from 'vue'
import { fetchStatus, type ApiStatus } from '../api/status'
import { formatElapsed, formatLasting } from '../composables/useElapsed'
import UiSection from '../components/ui/UiSection.vue'
import UiButton from '../components/ui/UiButton.vue'
import UiStatus, { type StatusTone } from '../components/ui/UiStatus.vue'

const DATABASE_LABELS: Record<ApiStatus['database'], string> = {
  ok: 'bağlı',
  unavailable: 'erişilemiyor',
}
const MIGRATION_LABELS: Record<ApiStatus['migrations'], string> = {
  current: 'güncel',
  pending: 'bekleyen var',
  unknown: 'bilinmiyor',
}

// null while loading and when the API is unreachable; `loading` tells the two apart.
const status = shallowRef<ApiStatus | null>(null)
const loading = shallowRef(true)

// Only the newest request may update the page, so a slow old answer never overwrites it.
let inFlight: AbortController | undefined

async function load() {
  inFlight?.abort()
  const request = new AbortController()
  inFlight = request
  loading.value = true

  let next: ApiStatus | null = null
  try {
    next = await fetchStatus(request.signal)
  } catch {
    // Unreachable, wrong shape or aborted. The aborted case is dropped just below.
  }
  if (request.signal.aborted) {
    return
  }
  status.value = next
  loading.value = false
}

interface Row {
  label: string
  value: string
  tone: StatusTone
}

const rows = computed<Row[]>(() => {
  const s = status.value
  return [
    { label: 'API', value: s ? 'erişilebilir' : 'erişilemiyor', tone: s ? 'success' : 'danger' },
    {
      label: 'Veritabanı',
      value: s ? DATABASE_LABELS[s.database] : 'erişilemiyor',
      tone: s?.database === 'ok' ? 'success' : 'danger',
    },
    {
      label: "Migration'lar",
      value: s ? MIGRATION_LABELS[s.migrations] : 'bilinmiyor',
      tone: s?.migrations === 'current' ? 'success' : s ? 'warning' : 'neutral',
    },
    seedRow(s),
    workerRow(s),
    { label: 'LLM', value: s ? s.llm_provider : 'bilinmiyor', tone: s ? 'info' : 'neutral' },
  ]
})

// The worker's heartbeat (FR-OBS-01, A-23): whether the send service runs, and when it
// last answered, in plain words (the ux-reviewer's U13). It is read once the migrations
// are current.
function workerRow(s: ApiStatus | null): Row {
  const label = 'Gönderim servisi'
  const w = s?.worker
  if (!w) {
    return { label, value: 'bilinmiyor', tone: 'neutral' }
  }
  if (w.age_seconds === null) {
    return { label, value: 'hiç çalışmadı', tone: 'warning' }
  }
  if (w.stale) {
    return { label, value: `${formatLasting(w.age_seconds)} yanıt vermiyor`, tone: 'warning' }
  }
  const age = w.age_seconds < 5 ? 'az önce' : `${formatElapsed(w.age_seconds)} önce`
  return { label, value: `çalışıyor, ${age} yanıt verdi`, tone: 'success' }
}

const countFormat = new Intl.NumberFormat('tr-TR')

// The seeded users can be counted only once the migrations are current.
function seedRow(s: ApiStatus | null): Row {
  const label = 'Örnek veri'
  if (s?.database !== 'ok' || s.migrations !== 'current') {
    return { label, value: 'bilinmiyor', tone: 'neutral' }
  }
  if (s.seeded_users === 0) {
    return { label, value: 'yüklenmedi', tone: 'warning' }
  }
  return { label, value: `${countFormat.format(s.seeded_users)} kullanıcı`, tone: 'success' }
}

onMounted(load)
onScopeDispose(() => inFlight?.abort())
</script>

<template>
  <div class="status-view">
    <div class="status-intro">
      <h1 class="t-h1">Sistem durumu</h1>
      <p class="t-body t-muted">
        Arayüzün nginx üzerinden API'ye, API'nin de veritabanına ulaşıp ulaşmadığı.
      </p>
    </div>
    <UiSection title="Bağlantılar">
      <template #actions>
        <UiButton icon="refresh-cw" @click="load">Yenile</UiButton>
      </template>
      <div aria-live="polite" :aria-busy="loading">
        <p v-if="loading" class="t-sm t-muted">Kontrol ediliyor…</p>
        <dl v-else class="status-rows">
          <div v-for="row in rows" :key="row.label" class="status-row">
            <dt class="t-label t-muted">{{ row.label }}</dt>
            <dd>
              <UiStatus :tone="row.tone">{{ row.value }}</UiStatus>
            </dd>
          </div>
        </dl>
      </div>
    </UiSection>
  </div>
</template>

<style scoped>
.status-view {
  display: grid;
  gap: var(--space-8);
}

.status-intro {
  display: grid;
  gap: var(--space-2);
}

.status-rows {
  display: grid;
  gap: var(--space-3);
}

/* The label sits on the value's first line, also when the value wraps (U13). */
.status-row {
  display: grid;
  grid-template-columns: var(--label-width) 1fr;
  align-items: baseline;
  gap: var(--space-4);
}
</style>
