<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import { searchCompanies } from '../contacts/choices'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import SearchInput from '../ui/SearchInput.vue'
import SelectInput from '../ui/SelectInput.vue'
import type { Choice } from '../ui/search'
import TicketFields from './TicketFields.vue'
import { fieldValue, inputValue, stored, useFieldValue, useReload, type Settings, type Ticket } from './tickets'

const props = defineProps<{
  settings: Settings; id?: string; ticket?: Ticket; contact?: string; link?: string
  contacts?: Choice[]; companies?: Choice[]; converted?: boolean
}>()
const emit = defineEmits<{ saved: [id: string] }>()
const open = defineModel<boolean>('open', { required: true })
const { t } = useI18n()
// The parent mounts a fresh form for each edit. Live updates replace only the comparison copy.
const before = props.ticket
// Keep the draft baseline separate from the values reviewed on a refused save.
const reviewed = new Map<string, Ticket['fields'][string] | undefined>()
let reviewedCompany = before?.company
const display = useFieldValue()
const redefine = useReload()
const type = ref(before?.type ?? '')
const draft = ref<Record<string, string>>({})
const contact = ref(props.contact ?? '')
const company = ref(before?.company ?? '')
const channel = ref('messenger')
const choices = computed(() => props.settings.types.filter(row => !row.archived &&
  (props.link ? row.category !== 'Customer' : !props.id || row.category === 'Customer')))
const selected = computed(() => props.settings.types.find(row => row.id === type.value))
const customer = computed(() => !props.id && selected.value?.category === 'Customer')
// What was typed stays visible if the field is archived meanwhile.
const typed = (f: Settings['types'][number]['fields'][number]) => draft.value[f.id] !== undefined && draft.value[f.id] !== inputValue(f, stored(before, f))
const fields = computed(() => selected.value?.fields.filter(f => !f.archived || typed(f)) ?? [])
const title = computed(() => t(before ? 'tickets.edit' : props.id ? 'tickets.make' : props.link ? 'tickets.newInternal' : 'tickets.new'))
const errors = ref<Record<string, string>>({})
const problem = ref('')
watch(type, () => {
  draft.value = Object.fromEntries(fields.value.map(f => [f.id, inputValue(f, stored(before, f))]))
  errors.value = {}
  problem.value = ''
}, { immediate: true })
const snapshot = () => JSON.stringify([type.value, contact.value, channel.value, company.value, draft.value])
const initial = snapshot()
let saved = ''
function save() {
  problem.value = ''
  const wrong: Record<string, string> = {}
  if (!selected.value) wrong.type = t('picker.choose')
  if (!props.id && !contact.value) wrong.contact = t('picker.choose')
  // A field can be new since the form was opened.
  const changes = fields.value.filter(f => (draft.value[f.id] ?? inputValue(f, stored(before, f))) !== inputValue(f, stored(before, f)))
  const values = Object.fromEntries(changes.map(f => {
    const text = draft.value[f.id] ?? ''
    const value = fieldValue(f, text)
    if (f.archived) wrong[f.id] = t('tickets.fieldArchived')
    if (typeof value === 'number' && !Number.isFinite(value)) wrong[f.id] = t('tickets.check')
    return [f.name, value]
  }))
  const changedCompany = company.value !== (before?.company ?? '')
  // Only competing edits conflict. Unchanged fields stay out of the request.
  for (const f of changes) {
    const latest = stored(props.ticket, f)
    const known = reviewed.has(f.id) ? reviewed.get(f.id) : stored(before, f)
    if (latest === known) continue
    reviewed.set(f.id, latest)
    wrong[f.id] = t('tickets.now', { value: display(f, latest) })
    problem.value = t('tickets.conflict')
  }
  if (changedCompany && reviewedCompany !== props.ticket?.company) {
    reviewedCompany = props.ticket?.company
    const name = props.companies?.find(c => c.value === reviewedCompany)?.label
    wrong.company = t('tickets.now', { value: name || reviewedCompany || '—' })
    problem.value = t('tickets.conflict')
  }
  if (props.converted) problem.value = t('tickets.conflict')
  errors.value = wrong
  if (problem.value || Object.keys(wrong).length) return
  const params = { path: { id: props.id! } }
  const body = { type: type.value, fields: values }
  const sent = before
    ? api.PUT('/api/greetwell/1/inbox/{id}/ticket', { params, body: { fields: values, ...(changedCompany && { company: company.value || null }) } })
    : props.id ? api.POST('/api/greetwell/1/inbox/{id}/ticket', { params, body })
      : api.POST('/api/greetwell/1/tickets', { body: { ...body, contact: contact.value, link: props.link,
        ...(customer.value && { channel: channel.value as 'email' | 'messenger' }) } })
  return sent.then(reply => {
    if (reply.data) saved = 'id' in reply.data ? reply.data.id : props.id!
    const problems = reply.error?.error.fields
    for (const f of fields.value) {
      if (problems?.[f.id]) wrong[f.id] = t('tickets.fill')
      else if (problems && Object.hasOwn(problems, f.name)) wrong[f.id] = t('tickets.check')
    }
    if (problems?.contact) wrong.channel = t('tickets.noAddress')
    errors.value = { ...wrong }
    if (reply.response.status === 400) void redefine()
    return reply
  })
}
function refused(status: number) {
  if (status === 409) problem.value = t('tickets.conflict')
  else if (status === 400 && !Object.keys(errors.value).length) problem.value = t('tickets.check')
  return !!problem.value || !!Object.keys(errors.value).length
}
</script>

<template>
  <FormDialog v-model:open="open" :title="title" :dirty="snapshot() !== initial" :save="save" :refused="refused" @saved="emit('saved', saved)" @keydown.esc.capture.prevent>
    <FormField v-if="!before" :label="t('tickets.type')" :error="errors.type" :hint="selected?.description">
      <SelectInput v-model="type" :options="[{ value: '', label: '—' }, ...choices.map(row => ({ value: row.id, label: row.name }))]" />
    </FormField>
    <FormField v-if="contacts && contacts.length > 1" :label="t('contacts.person')" :error="errors.contact">
      <SelectInput v-model="contact" :options="[{ value: '', label: '—' }, ...contacts]" />
    </FormField>
    <FormField v-if="customer" :label="t('tickets.channel')" :error="errors.channel">
      <SelectInput v-model="channel" :options="[{ value: 'messenger', label: t('tickets.chat') }, ...(settings.hasMailbox ? [{ value: 'email', label: t('tickets.email') }] : [])]" />
    </FormField>
    <p class="mb-4 font-bold">{{ t('tickets.private') }}</p>
    <TicketFields v-model="draft" :fields="fields" :errors="errors" />
    <FormField v-if="before && companies" :label="t('contacts.company')" :error="errors.company">
      <SearchInput v-model="company" :options="companies" :search="searchCompanies" clearable />
    </FormField>
    <p v-if="problem" role="alert" class="font-bold text-accent">{{ problem }}</p>
  </FormDialog>
</template>
