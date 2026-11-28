<script setup lang="ts">
import { computed, onMounted, onScopeDispose, shallowRef } from 'vue'
import { fetchStatus, type ApiStatus } from '../api/status'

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

const rows = computed(() => [
  { label: 'API', value: status.value ? 'erişilebilir' : 'erişilemiyor' },
  {
    label: 'Veritabanı',
    value: status.value ? DATABASE_LABELS[status.value.database] : 'erişilemiyor',
  },
  {
    label: "Migration'lar",
    value: status.value ? MIGRATION_LABELS[status.value.migrations] : 'bilinmiyor',
  },
  { label: 'LLM', value: status.value ? status.value.llm_provider : 'bilinmiyor' },
])

onMounted(load)
onScopeDispose(() => inFlight?.abort())
</script>

<template>
  <div>
    <h1>Smart Campaign Composer</h1>
    <section aria-labelledby="status-heading">
      <h2 id="status-heading">Sistem durumu</h2>
      <div aria-live="polite" :aria-busy="loading">
        <p v-if="loading">Kontrol ediliyor…</p>
        <dl v-else>
          <div v-for="row in rows" :key="row.label">
            <dt>{{ row.label }}</dt>
            <dd>{{ row.value }}</dd>
          </div>
        </dl>
      </div>
      <button type="button" @click="load">Yenile</button>
    </section>
  </div>
</template>
