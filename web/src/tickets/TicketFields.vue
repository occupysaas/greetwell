<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'
import { useFieldLabel, type Field } from './tickets'

defineProps<{ fields: Field[]; errors: Record<string, string> }>()
const draft = defineModel<Record<string, string>>({ required: true })
const label = useFieldLabel()
const { t } = useI18n()
const choices = (field: Field) => [
  { value: '', label: '—' },
  ...(field.kind === 'boolean'
    ? [{ value: 'true', label: t('contacts.yes') }, { value: 'false', label: t('c2.no') }]
    : field.items.filter(item => !item.archived || item.id === draft.value[field.id])
      .map(item => ({ value: item.id, label: item.text, disabled: item.archived }))),
]
</script>

<template>
  <FormField v-for="f in fields" :key="f.id" :label="label(f.name)" :error="errors[f.id]"
    :hint="[f.required && t('tickets.required'), f.description].filter(Boolean).join(' · ')">
    <SelectInput v-if="f.kind === 'list' || f.kind === 'boolean'" v-model="draft[f.id]" :options="choices(f)" />
    <TextInput v-else-if="f.kind === 'datetime'" v-model="draft[f.id]" type="datetime-local" step="1" />
    <TextArea v-else-if="f.multiline" v-model="draft[f.id]" dir="auto" />
    <TextInput v-else v-model="draft[f.id]" dir="auto" :inputmode="f.kind === 'integer' ? 'numeric' : f.kind === 'decimal' ? 'decimal' : 'text'" />
  </FormField>
</template>
