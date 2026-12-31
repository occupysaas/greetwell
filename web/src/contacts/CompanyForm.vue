<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import TextInput from '../ui/TextInput.vue'
import AttributeFields from './AttributeFields.vue'
import { useAttributeForm, type Values } from './attributes'
import { webAddress } from './text'

// Creates a company, or edits the one in `company`.
const props = defineProps<{ company?: Schemas['company'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [id: string] }>()
const { t } = useI18n()

const empty = { name: '', website: '', industry: '', plan: '', size: '', companyId: '' }
type Name = keyof typeof empty
const values = reactive({ ...empty })
let before = { ...empty }
const problems = ref<Partial<Record<Name, string>>>({})
const custom = useAttributeForm('company')
watch(open, (shown) => {
  if (!shown) return
  const c = props.company
  before = c ? { name: c.name ?? '', website: c.website ?? '', industry: c.industry ?? '', plan: c.plan?.name ?? '', size: String(c.size ?? ''), companyId: c.company_id ?? '' } : { ...empty }
  Object.assign(values, before)
  problems.value = {}
  void custom.start((c?.custom_attributes ?? {}) as Values)
}, { immediate: true })
const changed = () => (Object.keys(empty) as Name[]).filter((k) => values[k].trim() !== before[k])
const dirty = computed(() => changed().length > 0 || custom.dirty.value)

let saved = ''
function save() {
  problems.value = {}
  if (!values.name.trim()) problems.value.name = t('companies.nameMissing')
  if (values.website.trim() && !webAddress(values.website.trim())) problems.value.website = t('companies.websiteWrong')
  if (!/^\d{0,9}$/.test(values.size.trim())) problems.value.size = t('companies.sizeWrong')
  const attributes = custom.read()
  if (Object.keys(problems.value).length || !attributes) return
  const some = Object.keys(attributes).length > 0
  const sent = (k: Name) => (k === 'size' ? (values.size.trim() ? Number(values.size) : null) : values[k].trim() || null)
  const request = props.company
    ? api.PUT('/companies/{company_id}', { params: { path: { company_id: props.company.id! } }, body: { ...Object.fromEntries(changed().map((k) => [k, sent(k)])), ...(some && { custom_attributes: attributes }) } as Schemas['update_company_request'] })
    : api.POST('/api/greetwell/1/companies', { body: { ...Object.fromEntries((Object.keys(empty) as Name[]).filter((k) => values[k].trim()).map((k) => [k, sent(k)])), ...(some && { customAttributes: attributes }) } as Schemas['NewCompany'] })
  return request.then((reply) => {
    saved = reply.data?.id ?? ''
    custom.refuse(reply.error)
    return reply
  })
}
function refused(status: number) {
  if (status === 409) problems.value.companyId = t('companies.exists')
  return status === 409 || custom.problems.value.size > 0
}
</script>

<template>
  <FormDialog v-model:open="open" :title="company ? t('companies.edit') : t('companies.new')" :dirty="dirty" :save="save" :refused="refused" @saved="emit('saved', saved)">
    <FormRow>
      <FormField :label="t('contacts.name')" :error="problems.name"><TextInput v-model="values.name" autocomplete="off" dir="auto" /></FormField>
      <FormField :label="t('companies.website')" :error="problems.website"><TextInput v-model="values.website" autocomplete="off" dir="ltr" /></FormField>
      <FormField :label="t('companies.industry')"><TextInput v-model="values.industry" autocomplete="off" dir="auto" /></FormField>
      <FormField :label="t('companies.size')" :error="problems.size"><TextInput v-model="values.size" autocomplete="off" inputmode="numeric" dir="ltr" /></FormField>
      <FormField :label="t('companies.plan')"><TextInput v-model="values.plan" autocomplete="off" dir="auto" /></FormField>
      <!-- It never changes once the company exists. -->
      <FormField v-if="!company" :label="t('companies.companyId')" :hint="t('companies.companyIdHint')" :error="problems.companyId"><TextInput v-model="values.companyId" autocomplete="off" dir="ltr" /></FormField>
    </FormRow>
    <AttributeFields :form="custom" />
  </FormDialog>
</template>
