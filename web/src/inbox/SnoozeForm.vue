<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import { showTime } from '../contacts/text'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'

const props = defineProps<{ id: string; me: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const choice = ref('later')
const own = ref('')
const problem = ref('')
const now = ref(new Date())
/** At nine in the morning, some days from now, in this browser's time zone. */
const morning = (days: number) => new Date(now.value.getFullYear(), now.value.getMonth(), now.value.getDate() + days, 9)
const times = computed(() => ({
  later: new Date(now.value.getTime() + 3 * 3_600_000),
  tomorrow: morning(1),
  monday: morning(((8 - now.value.getDay()) % 7) || 7),
}))
watch(open, (shown) => {
  if (!shown) return
  now.value = new Date()
  choice.value = 'later'
  own.value = problem.value = ''
})
const options = computed(() => [
  ...Object.entries(times.value).map(([value, time]) => ({ value, label: `${t(`inbox.snooze.${value}`)} (${showTime(time.getTime() / 1000)})` })),
  { value: 'own', label: t('inbox.snooze.own') },
])
function save() {
  const time = choice.value === 'own' ? new Date(own.value) : times.value[choice.value as keyof typeof times.value]
  problem.value = time.getTime() > Date.now() ? '' : t('inbox.snooze.wrong')
  if (problem.value) return
  return api.POST('/conversations/{conversation_id}/parts', {
    params: { path: { conversation_id: props.id } },
    body: { message_type: 'snoozed', admin_id: props.me, snoozed_until: Math.floor(time.getTime() / 1000) },
  })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('inbox.snooze')" :dirty="choice !== 'later' || !!own" :save="save" :action="t('inbox.snooze')" @saved="emit('saved')">
    <FormField :label="t('inbox.snooze.until')" :hint="t('inbox.snooze.hint')"><SelectInput v-model="choice" :options="options" /></FormField>
    <FormField v-if="choice === 'own'" :label="t('inbox.snooze.time')" :error="problem"><TextInput v-model="own" type="datetime-local" /></FormField>
  </FormDialog>
</template>
