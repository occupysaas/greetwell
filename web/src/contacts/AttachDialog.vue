<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import SearchInput from '../ui/SearchInput.vue'
import { searchCompanies, searchContacts } from './choices'

// Puts a contact into a company. One of them is given, and the other is chosen here.
const props = defineProps<{ contact?: string; company?: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const chosen = ref('')
const problem = ref('')
watch(open, () => (chosen.value = problem.value = ''))
watch(chosen, () => (problem.value = ''))
function save() {
  if (!chosen.value) {
    problem.value = t('picker.choose')
    return
  }
  return api.POST('/contacts/{contact_id}/companies', { params: { path: { contact_id: props.contact ?? chosen.value } }, body: { id: props.company ?? chosen.value } })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="contact ? t('contacts.addCompany') : t('companies.addPerson')" :dirty="!!chosen" :save="save" :action="t('action.add')" @saved="emit('saved')">
    <FormField :label="contact ? t('contacts.company') : t('contacts.person')" :error="problem"><SearchInput v-model="chosen" :search="contact ? searchCompanies : searchContacts" /></FormField>
  </FormDialog>
</template>
