<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import CheckBox from '../ui/CheckBox.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'

const props = defineProps<{ id: string; networkOnly: boolean }>()
const emit = defineEmits<{ close: []; done: [] }>()
const { t } = useI18n()
const params = { path: { id: props.id } }
const network = ref<string | null>()
const include = ref(false)
const loading = ref(false)
const busy = ref(false)
const changed = ref(false)
const failed = ref(false)

// Keep the mark the person agreed to, even if the profile updates live.
async function load() {
  loading.value = true
  failed.value = false
  include.value = false
  network.value = undefined
  const { data } = await api.GET('/api/greetwell/1/contacts/{id}', { params }).catch(() => ({ data: undefined }))
  loading.value = false
  network.value = data?.network
  failed.value = !data
  if (props.networkOnly && data && !network.value) changed.value = true
}
void load()

async function block() {
  if (busy.value || network.value === undefined || (props.networkOnly && !network.value)) return
  busy.value = true
  failed.value = changed.value = false
  const body = (props.networkOnly || include.value) && network.value ? { network: network.value } : {}
  const reply = await api.POST('/api/greetwell/1/contacts/{id}/block', { params, body }).catch(() => undefined)
  busy.value = false
  if (reply?.response.ok) {
    emit('close')
    emit('done')
  } else if (reply?.response.status === 409 && reply.error?.error.message === 'network_changed') {
    changed.value = true
    await load()
  } else failed.value = true
}
</script>

<template>
  <AppDialog :open="true" :title="t(networkOnly ? 'contacts.blockNetwork' : 'contacts.block')" @update:open="emit('close')" @keydown.esc.prevent @cancel.capture.self.prevent="$event.stopImmediatePropagation()">
    <p>{{ t(networkOnly ? 'contacts.networkEffect' : 'contacts.blockEffect') }}</p>
    <p v-if="networkOnly" class="text-sm text-muted">{{ t('contacts.networkHint') }}</p>
    <LoadingSpinner v-if="loading" />
    <CheckBox v-else-if="network && !networkOnly" v-model="include" :disabled="busy" :label="t('contacts.includeNetwork')" :hint="t('contacts.networkHint')" />
    <div role="alert" class="mt-2 font-bold text-accent">
      <p v-if="changed">{{ t('contacts.networkChanged') }}</p>
      <p v-if="failed">{{ t('error.connection') }}</p>
    </div>
    <template #footer>
      <AppButton @click="emit('close')">{{ t('action.cancel') }}</AppButton>
      <AppButton v-if="!loading && (network === undefined || (networkOnly && !network))" @click="load">{{ t('error.retry') }}</AppButton>
      <AppButton v-else variant="danger" :disabled="loading || busy" @click="block">{{ busy ? t('state.loading') : t(networkOnly ? 'contacts.blockNetwork' : 'contacts.block') }}</AppButton>
    </template>
  </AppDialog>
</template>
