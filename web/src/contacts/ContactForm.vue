<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import SearchInput from '../ui/SearchInput.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import AttributeFields from './AttributeFields.vue'
import { useAttributeForm, type Values } from './attributes'
import { useTeammates } from './choices'

// Creates a contact, or edits the one in `contact`.
const props = defineProps<{ contact?: Schemas['contact'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [id: string] }>()
const { t } = useI18n()
const teammates = useTeammates()

const empty = { role: 'user', name: '', email: '', phone: '', external_id: '', owner_id: '' }
type Name = keyof typeof empty
const values = reactive({ ...empty })
let before = { ...empty }
const problems = ref<Partial<Record<Name, string>>>({})
const custom = useAttributeForm('contact')
watch(open, (shown) => {
  if (!shown) return
  const c = props.contact
  before = c ? { role: c.role ?? 'user', name: c.name ?? '', email: c.email ?? '', phone: c.phone ?? '', external_id: c.external_id ?? '', owner_id: String(c.owner_id ?? '') } : { ...empty }
  Object.assign(values, before)
  problems.value = {}
  void custom.start((c?.custom_attributes ?? {}) as Values)
}, { immediate: true })
const changed = () => (Object.keys(empty) as Name[]).filter((k) => values[k].trim() !== before[k])
const dirty = computed(() => changed().length > 0 || custom.dirty.value)
const roles = computed(() => [{ value: 'user', label: t('contacts.user') }, { value: 'lead', label: t('contacts.lead') }])
const owners = computed(() => {
  const all = teammates.value.map((a) => ({ value: a!.id!, label: a!.name! }))
  // Someone who left can still be the owner.
  if (before.owner_id && !all.some((o) => o.value === before.owner_id)) all.push({ value: before.owner_id, label: t('contacts.formerOwner') })
  return [{ value: '', label: t('contacts.noOwner') }, ...all]
})

let saved = ''
function save() {
  problems.value = {}
  if (!values.name.trim() && !values.email.trim() && !values.phone.trim() && !values.external_id.trim()) problems.value.name = t('contacts.needSomething')
  else if (values.email.trim() && !/^\S+@\S+$/.test(values.email.trim())) problems.value.email = t('contacts.emailWrong')
  const attributes = custom.read()
  if (Object.keys(problems.value).length || !attributes) return
  // Only what changed, so that nobody else's change is lost.
  const names = props.contact ? changed() : (Object.keys(empty) as Name[]).filter((k) => values[k].trim())
  const body = Object.fromEntries(names.map((k) => [k, k === 'owner_id' ? (values[k] ? Number(values[k]) : null) : values[k].trim() || null])) as NonNullable<Schemas['update_contact_request']>
  if (Object.keys(attributes).length) body.custom_attributes = attributes
  const sent = props.contact ? api.PUT('/contacts/{contact_id}', { params: { path: { contact_id: props.contact.id! } }, body }) : api.POST('/contacts', { body: body as Schemas['create_contact_request'] })
  return sent.then((reply) => {
    saved = reply.data?.id ?? ''
    const errors = (reply.error as Schemas['error'] | undefined)?.errors ?? []
    for (const e of errors) if (e.field && e.field in empty) problems.value[e.field as Name] = e.field === 'email' ? t('contacts.emailWrong') : t('contacts.valueWrong')
    custom.refuse(reply.error)
    return reply
  })
}
function refused(status: number) {
  if (status === 409) problems.value[values.external_id.trim() ? 'external_id' : 'email'] = t('contacts.exists')
  return Object.keys(problems.value).length > 0 || custom.problems.value.size > 0
}
</script>

<template>
  <FormDialog v-model:open="open" :title="contact ? t('contacts.edit') : t('contacts.new')" :dirty="dirty" :save="save" :refused="refused" @saved="emit('saved', saved)">
    <FormRow>
      <FormField :label="t('contacts.name')" :error="problems.name"><TextInput v-model="values.name" autocomplete="off" dir="auto" /></FormField>
      <FormField :label="t('contacts.role')" :error="problems.role"><SelectInput v-model="values.role" :options="roles" /></FormField>
      <FormField :label="t('contacts.email')" :error="problems.email"><TextInput v-model="values.email" type="email" autocomplete="off" dir="ltr" /></FormField>
      <FormField :label="t('contacts.phone')" :error="problems.phone"><TextInput v-model="values.phone" autocomplete="off" dir="ltr" /></FormField>
      <FormField :label="t('contacts.owner')" :error="problems.owner_id"><SearchInput v-model="values.owner_id" :options="owners" /></FormField>
      <FormField :label="t('contacts.externalId')" :hint="t('contacts.externalIdHint')" :error="problems.external_id"><TextInput v-model="values.external_id" autocomplete="off" dir="ltr" /></FormField>
    </FormRow>
    <AttributeFields :form="custom" />
  </FormDialog>
</template>
