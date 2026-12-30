<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import CheckBox from '../ui/CheckBox.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'

// Says whether one is away. It is saved at once.
const { t } = useI18n()
const id = ref('')
const away = ref(false)
const handsOver = ref(false)
const state = ref<'loading' | 'failed' | 'done'>('loading')
const busy = ref(false)
const failed = ref(false)
async function load() {
  const { data } = await api.GET('/me').catch(() => ({ data: undefined }))
  if (data) [id.value, away.value, handsOver.value] = [data.id!, !!data.away_mode_enabled, !!data.away_mode_reassign]
  state.value = data ? 'done' : 'failed'
}
void load()
async function save(change: { away?: boolean; handsOver?: boolean }) {
  busy.value = true
  // Shown at once, so that the boxes go back if this fails.
  away.value = change.away ?? away.value
  handsOver.value = change.handsOver ?? handsOver.value
  const { data } = await api.PUT('/admins/{admin_id}/away', {
    params: { path: { admin_id: Number(id.value) } },
    body: { away_mode_enabled: away.value, away_mode_reassign: handsOver.value },
  }).catch(() => ({ data: undefined }))
  busy.value = false
  failed.value = !data
  // What the server says, also after it refused.
  if (data) [away.value, handsOver.value] = [!!data.away_mode_enabled, !!data.away_mode_reassign]
  else await load()
}
</script>

<template>
  <section class="mt-8 max-w-prose">
    <h2 class="mb-2 text-xl">{{ t('away.title') }}</h2>
    <LoadingSpinner v-if="state === 'loading'" />
    <template v-else-if="state === 'done'">
      <CheckBox :model-value="away" :disabled="busy" :label="t('away.away')" :hint="t('away.awayHint')" @update:model-value="save({ away: $event })" />
      <CheckBox :model-value="handsOver" :disabled="busy" :label="t('away.handsOver')" :hint="t('away.handsOverHint')" @update:model-value="save({ handsOver: $event })" />
    </template>
    <div role="alert"><p v-if="failed || state === 'failed'" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
  </section>
</template>
