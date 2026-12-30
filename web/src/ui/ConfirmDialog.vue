<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from './AppButton.vue'
import AppDialog from './AppDialog.vue'

// Asks before something that can't be undone. `act` does it.
const props = defineProps<{ title: string; text: string; action: string; act: () => Promise<{ response: Response }> }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ done: [] }>()
const { t } = useI18n()
const busy = ref(false)
const failed = ref(false)
watch(open, () => (failed.value = false))
async function go() {
  if (busy.value) return
  busy.value = true
  failed.value = false
  const reply = await props.act().catch(() => undefined)
  busy.value = false
  failed.value = !reply?.response.ok
  if (failed.value) return
  open.value = false
  emit('done')
}
</script>

<template>
  <AppDialog v-model:open="open" :title="title">
    <p class="wrap-anywhere">{{ text }}</p>
    <slot />
    <div role="alert"><p v-if="failed" class="mt-4 font-bold text-accent">{{ t('error.connection') }}</p></div>
    <template #footer>
      <AppButton @click="open = false">{{ t('action.cancel') }}</AppButton>
      <AppButton variant="danger" :aria-busy="busy" @click="go">{{ busy ? t('state.loading') : action }}</AppButton>
    </template>
  </AppDialog>
</template>
