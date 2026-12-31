<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import type { Attribute, AttributeForm } from './attributes'

// A field for each custom attribute, with the control that its type needs.
const props = defineProps<{ form: AttributeForm }>()
const { t } = useI18n()
const { shown, values, problems, failed } = props.form
function choices(a: Attribute) {
  const none = { value: '', label: t('c2.notSet') }
  if (a.data_type === 'boolean') return [none, { value: 'true', label: t('contacts.yes') }, { value: 'false', label: t('c2.no') }]
  const options = a.options ?? []
  const now = values.value.get(a.name!)
  // The value can be one that is no longer an option.
  return [none, ...(now && !options.includes(now) ? [now, ...options] : options).map((o) => ({ value: o, label: o }))]
}
</script>

<template>
  <div role="alert"><p v-if="failed" class="mb-4 font-bold text-accent">{{ t('c2.attributesFailed') }}</p></div>
  <fieldset v-if="shown.length">
    <legend class="mb-2 font-bold">{{ t('c2.attributesTitle') }}</legend>
    <FormRow>
      <FormField v-for="a in shown" :key="a.name" :label="a.label || a.name!" :hint="a.description" :error="problems.get(a.name!)">
        <SelectInput v-if="a.data_type === 'boolean' || a.options?.length" :model-value="values.get(a.name!)" :options="choices(a)" @update:model-value="values.set(a.name!, $event)" />
        <TextInput
          v-else
          :model-value="values.get(a.name!)"
          :type="a.data_type === 'date' ? 'date' : 'text'"
          :inputmode="a.data_type === 'float' ? 'decimal' : undefined"
          :dir="a.data_type === 'string' ? 'auto' : 'ltr'"
          autocomplete="off"
          @update:model-value="values.set(a.name!, $event)"
        />
      </FormField>
    </FormRow>
  </fieldset>
</template>
