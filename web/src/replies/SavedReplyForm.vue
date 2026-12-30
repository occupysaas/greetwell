<script setup lang="ts">
import { computed, reactive, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { insertAt } from '../inbox/mentions'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import CheckBox from '../ui/CheckBox.vue'
import FormActions from '../ui/FormActions.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'
import { canBeEmpty, fields, placeholder, type Field } from './fields'

// Saves a new reply, or changes `reply`. `shared` is what a new one starts with.
const props = defineProps<{ reply?: Schemas['SavedReply']; shared: boolean }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [shared: boolean] }>()
const { t } = useI18n()
const session = useSessionStore()
const values = reactive({ name: '', text: '', shared: false })
let before = ''
const problems = reactive({ name: '', text: '' })
const field = ref<string>(fields[0])
const fallback = ref('')
watch(open, (shown) => {
  if (!shown) return
  const { name, text, shared } = props.reply ?? { name: '', text: '', shared: props.shared }
  Object.assign(values, { name, text, shared })
  before = JSON.stringify(values)
  Object.assign(problems, { name: '', text: '' })
  field.value = fields[0]
  fallback.value = ''
}, { immediate: true })
const dirty = computed(() => JSON.stringify(values) !== before)

const box = useTemplateRef<HTMLElement>('box')
function insert() {
  const area = box.value?.querySelector('textarea')
  if (!area) return
  area.focus()
  insertAt(area, placeholder(field.value as Field, fallback.value))
  fallback.value = ''
}
function save() {
  problems.name = values.name.trim() ? '' : t('companies.nameMissing')
  problems.text = values.text.trim() ? '' : t('inbox.textMissing')
  if (problems.name || problems.text) return
  const body = { ...values, name: values.name.trim() }
  return props.reply
    ? api.PUT('/api/greetwell/1/saved-replies/{id}', { params: { path: { id: props.reply.id } }, body })
    : api.POST('/api/greetwell/1/saved-replies', { body })
}
function refused(status: number) {
  if (status === 409) problems.name = t('replies.exists')
  else if (status === 422) problems.name = t('replies.tooMany')
  else if (status === 400) problems.text = t('replies.unknownField')
  return [400, 409, 422].includes(status)
}
</script>

<template>
  <FormDialog v-model:open="open" :title="reply ? t('replies.edit') : t('replies.add')" :dirty="dirty" :save="save" :refused="refused" @saved="emit('saved', values.shared)">
    <FormField :label="t('contacts.name')" :hint="t('replies.nameHint')" :error="problems.name"><TextInput v-model="values.name" autocomplete="off" maxlength="100" dir="auto" /></FormField>
    <div ref="box"><FormField :label="t('replies.text')" :error="problems.text"><TextArea v-model="values.text" maxlength="10000" /></FormField></div>
    <FormRow>
      <FormField :label="t('replies.field')" :hint="t('replies.fieldHint')"><SelectInput v-model="field" :options="fields.map((value) => ({ value, label: t(`field.${value}`) }))" /></FormField>
      <FormField v-if="canBeEmpty(field as Field)" :label="t('replies.fallback')" :hint="t('replies.fallbackHint')"><TextInput v-model="fallback" autocomplete="off" maxlength="100" dir="auto" @keydown.enter.prevent="insert" /></FormField>
      <FormActions><AppButton @click="insert">{{ t('replies.insertField') }}</AppButton></FormActions>
    </FormRow>
    <CheckBox v-if="session.may('write_shared_replies') && !reply?.shared" v-model="values.shared" :label="t('replies.share')" :hint="t('replies.shareHint')" />
  </FormDialog>
</template>
