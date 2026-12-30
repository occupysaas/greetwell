<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'

// How long closed conversations are kept. It says what would go before one saves.
const props = defineProps<{ days: number | null }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const values = reactive({ keep: 'forever', days: '' })
let before = ''
const problem = ref('')
watch(open, (shown) => {
  if (!shown) return
  Object.assign(values, props.days === null ? { keep: 'forever', days: '365' } : { keep: 'limited', days: String(props.days) })
  before = JSON.stringify(values)
  problem.value = ''
}, { immediate: true })
const dirty = computed(() => JSON.stringify(values) !== before)
const chosen = computed(() => {
  const n = /^\d{1,4}$/.test(values.days.trim()) ? Number(values.days) : 0
  return n >= 30 && n <= 3650 ? n : undefined
})

const going = ref<number>()
const failed = ref(false)
async function count(days: number) {
  failed.value = false
  const { data } = await api.GET('/api/greetwell/1/retention/preview', { params: { query: { days } } }).catch(() => ({ data: undefined }))
  if (days !== chosen.value) return
  going.value = data?.conversations
  failed.value = !data
}
let timer: ReturnType<typeof setTimeout> | undefined
watch(() => (open.value && values.keep === 'limited' ? chosen.value : undefined), (days) => {
  clearTimeout(timer)
  going.value = undefined
  failed.value = false
  if (!days) return
  timer = setTimeout(() => count(days), 300)
}, { immediate: true })

function save() {
  const limited = values.keep === 'limited'
  problem.value = limited && !chosen.value ? t('privacy.daysWrong') : ''
  if (problem.value) return
  // Nobody agrees to a number that they haven't seen.
  if (limited && going.value === undefined) {
    problem.value = t('privacy.countFirst')
    return void count(chosen.value!)
  }
  return api.PUT('/api/greetwell/1/retention', { body: { days: limited ? chosen.value! : null } })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('privacy.keep')" :dirty="dirty" :save="save" @saved="emit('saved')">
    <FormField :label="t('privacy.choice')"><SelectInput v-model="values.keep" :options="[{ value: 'forever', label: t('privacy.forever') }, { value: 'limited', label: t('privacy.limited') }]" /></FormField>
    <template v-if="values.keep === 'limited'">
      <FormField :label="t('privacy.days')" :hint="t('privacy.daysHint')" :error="problem"><TextInput v-model="values.days" inputmode="numeric" autocomplete="off" maxlength="4" /></FormField>
      <p role="status" class="min-h-6 font-bold">{{ failed ? t('error.text') : going === undefined ? '' : t('privacy.preview', { count: going }) }}</p>
      <p class="text-muted">{{ t('privacy.previewHint') }}</p>
    </template>
  </FormDialog>
</template>
