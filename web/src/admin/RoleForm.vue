<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import CheckBox from '../ui/CheckBox.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'

// Adds a role, or changes `role`.
const props = defineProps<{ role?: Schemas['Role'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()

type Permission = Schemas['Permission']
const all: Permission[] = ['write_conversations', 'delete_conversations', 'see_contacts', 'write_contacts', 'delete_contacts', 'write_shared_replies', 'export_contacts', 'see_teammate_numbers', 'write_help_center']
const empty = () => Object.fromEntries(all.map((p) => [p, false])) as Record<Permission, boolean>
const values = reactive({ name: '', conversations: 'all', chosen: empty() })
let before = ''
const problem = ref('')
watch(open, (shown) => {
  if (!shown) return
  values.name = props.role?.name ?? ''
  values.conversations = props.role?.conversations ?? 'all'
  values.chosen = empty()
  for (const p of props.role?.permissions ?? []) values.chosen[p] = true
  before = JSON.stringify(values)
  problem.value = ''
}, { immediate: true })
const dirty = computed(() => JSON.stringify(values) !== before)
const sees = computed(() => (['all', 'team', 'own', 'none'] as const).map((value) => ({ value, label: t(`sees.${value}`) })))
/** Without seeing something, nobody can change it. */
const possible = (p: Permission): boolean => {
  if (p === 'write_shared_replies') return possible('write_conversations') && values.chosen.write_conversations
  if (p === 'write_help_center') return true
  if (p === 'see_teammate_numbers') return values.conversations !== 'none'
  if (p === 'export_contacts' && values.conversations !== 'all') return false
  return p.endsWith('_conversations') ? values.conversations !== 'none' : p === 'see_contacts' || values.chosen.see_contacts
}

function save() {
  problem.value = values.name.trim() ? '' : t('companies.nameMissing')
  if (problem.value) return
  const body = { name: values.name.trim(), conversations: values.conversations as Schemas['Conversations'], permissions: all.filter((p) => values.chosen[p] && possible(p)) }
  return props.role
    ? api.PUT('/api/greetwell/1/roles/{id}', { params: { path: { id: props.role.id } }, body })
    : api.POST('/api/greetwell/1/roles', { body })
}
function refused(status: number) {
  if (status === 409) problem.value = t('team.roleExists')
  return status === 409
}
</script>

<template>
  <FormDialog v-model:open="open" :title="role ? t('team.editRole') : t('team.addRole')" :dirty="dirty" :save="save" :refused="refused" @saved="emit('saved')">
    <FormField :label="t('contacts.name')" :error="problem"><TextInput v-model="values.name" autocomplete="off" maxlength="100" dir="auto" /></FormField>
    <FormField :label="t('team.conversations')"><SelectInput v-model="values.conversations" :options="sees" /></FormField>
    <fieldset>
      <legend class="font-bold">{{ t('team.may') }}</legend>
      <CheckBox v-for="p in all" :key="p" v-model="values.chosen[p]" :disabled="!possible(p)" :label="t(`permission.${p}`)" />
    </fieldset>
  </FormDialog>
</template>
