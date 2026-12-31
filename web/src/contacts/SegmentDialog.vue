<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'

// Create or edit a saved contact or company segment.
const props = defineProps<{ model: 'contact' | 'company'; segment?: Schemas['SavedSegment'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [id: string] }>()
const { t } = useI18n()

const name = ref('')
const field = ref('name')
const operator = ref('~')
const value = ref('')
const nameProblem = ref('')
const valueProblem = ref('')
const initial = ref('')
const snapshot = () => JSON.stringify([name.value.trim(), field.value, operator.value, value.value.trim()])
const dirty = computed(() => snapshot() !== initial.value)
const attrs = shallowRef<Schemas['data_attribute'][]>([])
const tags = shallowRef<Schemas['TagSummary'][]>([])
/** Segments from the API can have more conditions than this form. Then only the name changes. */
const complex = computed(() => {
  const q = props.segment?.query
  return !!q && (!q.field || !['=', '!=', '~', '>', '<'].includes(q.operator ?? '') || (typeof q.value === 'object' && q.value !== null))
})

const fieldOptions = computed(() => {
  const base = props.model === 'company'
    ? [
        { value: 'name', label: t('contacts.name') },
        { value: 'plan', label: t('companies.plan') },
        { value: 'industry', label: t('companies.industry') },
        { value: 'tag_id', label: t('c2.tag') },
      ]
    : [
        { value: 'name', label: t('contacts.name') },
        { value: 'email', label: t('contacts.email') },
        { value: 'role', label: t('contacts.role') },
        { value: 'tag_id', label: t('c2.tag') },
      ]
  const custom = attrs.value.map((a) => ({ value: `custom_attributes.${a.name}`, label: a.label || a.name! }))
  return [...base, ...custom]
})

const selectedAttr = computed(() => {
  if (!field.value.startsWith('custom_attributes.')) return undefined
  const key = field.value.slice('custom_attributes.'.length)
  return attrs.value.find((a) => a.name === key)
})

const operatorOptions = computed(() => {
  if (field.value === 'tag_id' || field.value === 'role' || selectedAttr.value?.data_type === 'boolean') {
    return [
      { value: '=', label: t('c2.op.eq') },
      { value: '!=', label: t('c2.op.neq') },
    ]
  }
  if (selectedAttr.value?.data_type === 'integer' || selectedAttr.value?.data_type === 'float' || selectedAttr.value?.data_type === 'date') {
    return [
      { value: '=', label: t('c2.op.eq') },
      { value: '>', label: t('c2.op.gt') },
      { value: '<', label: t('c2.op.lt') },
    ]
  }
  return [
    { value: '=', label: t('c2.op.eq') },
    { value: '!=', label: t('c2.op.neq') },
    { value: '~', label: t('c2.op.contains') },
  ]
})

watch(field, () => {
  if (!operatorOptions.value.some((o) => o.value === operator.value)) {
    operator.value = operatorOptions.value[0]?.value ?? '='
  }
  if (selectedAttr.value?.data_type === 'boolean' && value.value !== 'true' && value.value !== 'false') {
    value.value = 'true'
  }
})

watch(open, async (shown) => {
  if (!shown) return
  nameProblem.value = ''
  valueProblem.value = ''
  // First, so that nothing that someone types while the rest loads is lost.
  const seg = props.segment
  name.value = seg?.name ?? ''
  field.value = (!complex.value && seg?.query.field) || 'name'
  operator.value = (!complex.value && seg?.query.operator) || '~'
  value.value = complex.value ? '' : String(seg?.query.value ?? '')
  initial.value = snapshot()
  const [aRes, tRes] = await Promise.all([
    api.GET('/data_attributes', { params: { query: { model: props.model, include_archived: true } } }),
    api.GET('/api/greetwell/1/tags'),
  ]).catch(() => [undefined, undefined])
  if (!open.value || props.segment !== seg) return
  attrs.value = (aRes?.data?.data ?? []).filter((a) => a.custom && (!a.archived || `custom_attributes.${a.name}` === seg?.query.field))
  tags.value = tRes?.data?.tags ?? []
  // Only now it is known that the number is a day.
  const raw = seg?.query.value
  if (selectedAttr.value?.data_type === 'date' && typeof raw === 'number' && value.value === String(raw)) {
    const untouched = !dirty.value
    value.value = new Date(raw * 1000).toISOString().slice(0, 10)
    if (untouched) initial.value = snapshot()
  }
}, { immediate: true })

let savedID = ''
function save() {
  nameProblem.value = ''
  valueProblem.value = ''
  const cleanName = name.value.trim()
  if (!cleanName) {
    nameProblem.value = t('c2.segmentNameMissing')
    return
  }
  if (props.segment && complex.value) return send(props.segment.query)
  let parsed: unknown = value.value.trim()
  if (!parsed) {
    valueProblem.value = t('c2.segmentValueMissing')
    return
  }
  if (field.value === 'tag_id' || selectedAttr.value?.data_type === 'integer') {
    const n = Number(parsed)
    if (!Number.isInteger(n)) {
      valueProblem.value = t('companies.sizeWrong')
      return
    }
    parsed = n
  } else if (selectedAttr.value?.data_type === 'float') {
    const n = Number(parsed)
    if (!Number.isFinite(n)) {
      valueProblem.value = t('c2.numberWrong')
      return
    }
    parsed = n
  } else if (selectedAttr.value?.data_type === 'date') {
    const text = String(parsed)
    const ms = /^\d{4}-\d{2}-\d{2}$/.test(text) ? Date.parse(`${text}T00:00:00Z`) : NaN
    if (!Number.isFinite(ms)) {
      valueProblem.value = t('c2.segmentValueMissing')
      return
    }
    parsed = Math.floor(ms / 1000)
  } else if (selectedAttr.value?.data_type === 'boolean') {
    parsed = parsed === 'true'
  }
  return send({ field: field.value, operator: operator.value, value: parsed })
}
function send(query: Schemas['SaveSegmentRequest']['query']) {
  const body: Schemas['SaveSegmentRequest'] = {
    name: name.value.trim(),
    model: props.model,
    personType: props.segment?.personType ?? (props.model === 'company' ? 'company' : 'contact'),
    query,
  }
  const req = props.segment
    ? api.PUT('/api/greetwell/1/segments/{id}', { params: { path: { id: props.segment.id } }, body })
    : api.POST('/api/greetwell/1/segments', { body })
  return req.then((reply) => {
    savedID = reply.data?.id ?? ''
    return reply
  })
}

function refused(status: number) {
  if (status === 409) {
    nameProblem.value = t('c2.segmentExists')
    return true
  }
  if (status === 400) {
    valueProblem.value = t('c2.segmentValueMissing')
    return true
  }
  return false
}
</script>

<template>
  <FormDialog v-model:open="open" :title="segment ? t('c2.editSegment') : t('c2.newSegment')" :dirty="dirty" :save="save" :refused="refused" @saved="emit('saved', savedID)">
    <FormRow>
      <FormField :label="t('contacts.name')" :error="nameProblem"><TextInput v-model="name" autocomplete="off" dir="auto" /></FormField>
      <template v-if="!complex">
      <FormField :label="t('c2.field')"><SelectInput v-model="field" :options="fieldOptions" /></FormField>
      <FormField :label="t('c2.operator')"><SelectInput v-model="operator" :options="operatorOptions" /></FormField>
      <FormField v-if="field === 'tag_id'" :label="t('c2.value')" :error="valueProblem">
        <SelectInput v-model="value" :options="[{ value: '', label: t('c2.chooseTag') }, ...tags.map((tg) => ({ value: tg.id, label: tg.name }))]" />
      </FormField>
      <FormField v-else-if="selectedAttr?.data_type === 'boolean'" :label="t('c2.value')" :error="valueProblem">
        <SelectInput v-model="value" :options="[{ value: 'true', label: t('contacts.yes') }, { value: 'false', label: t('c2.no') }]" />
      </FormField>
      <FormField v-else-if="selectedAttr?.data_type === 'date'" :label="t('c2.value')" :error="valueProblem">
        <TextInput v-model="value" type="date" />
      </FormField>
      <FormField v-else :label="t('c2.value')" :error="valueProblem"><TextInput v-model="value" autocomplete="off" dir="auto" /></FormField>
      </template>
    </FormRow>
    <p v-if="complex" class="text-muted">{{ t('c2.segmentComplex') }}</p>
  </FormDialog>
</template>
