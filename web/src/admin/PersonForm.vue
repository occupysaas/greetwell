<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import CheckBox from '../ui/CheckBox.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'

// Adds someone, or changes `person`.
const props = defineProps<{ person?: Schemas['Person']; roles: Schemas['Role'][] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()

const administrator = 'administrator'
const values = reactive({ name: '', email: '', role: '', password: '', active: true })
let before = ''
const problems = ref<{ name?: string; email?: string; password?: string; role?: string }>({})
watch(open, (shown) => {
  if (!shown) return
  const p = props.person
  Object.assign(values, {
    name: p?.name ?? '', email: p?.email ?? '', password: '', active: p?.active ?? true,
    role: p ? (p.administrator ? administrator : p.role) : (props.roles.find((r) => r.standard)?.id ?? ''),
  })
  before = JSON.stringify(values)
  problems.value = {}
}, { immediate: true })
const dirty = computed(() => JSON.stringify(values) !== before)
const options = computed(() => [...props.roles.map((r) => ({ value: r.id, label: r.name })), { value: administrator, label: t('account.administrator') }])

function save() {
  problems.value = {}
  const [name, email] = [values.name.trim(), values.email.trim()]
  if (!name) problems.value.name = t('companies.nameMissing')
  if (!props.person && !/^[^\s@]+@[^\s@]+$/.test(email)) problems.value.email = t('contacts.emailWrong')
  const length = [...values.password].length
  if (length && (length < 12 || length > 128)) problems.value.password = t('team.passwordWrong')
  if (Object.keys(problems.value).length) return
  const body = { name, administrator: values.role === administrator, role: values.role === administrator ? null : values.role, ...(length && { password: values.password }) }
  return props.person
    ? api.PUT('/api/greetwell/1/people/{id}', { params: { path: { id: props.person.id } }, body: { ...body, active: values.active } })
    : api.POST('/api/greetwell/1/people', { body: { ...body, email } })
}
function refused(status: number) {
  if (status !== 409) return false
  if (props.person) problems.value.role = t('team.lastAdministrator')
  else problems.value.email = t('team.exists')
  return true
}
</script>

<template>
  <FormDialog v-model:open="open" :title="person ? t('team.editPerson') : t('team.addPerson')" :dirty="dirty" :save="save" :refused="refused" @saved="emit('saved')">
    <FormField :label="t('contacts.name')" :error="problems.name"><TextInput v-model="values.name" autocomplete="off" maxlength="100" dir="auto" /></FormField>
    <!-- Single sign-on finds people by it, so it never changes. -->
    <FormField v-if="!person" :label="t('signIn.email')" :error="problems.email"><TextInput v-model="values.email" type="email" autocomplete="off" dir="ltr" /></FormField>
    <FormField :label="t('team.role')" :error="problems.role"><SelectInput v-model="values.role" :options="options" /></FormField>
    <FormField :label="person ? t('team.newPassword') : t('signIn.password')" :hint="person ? t('team.newPasswordHint') : t('team.passwordHint')" :error="problems.password"><TextInput v-model="values.password" type="password" autocomplete="new-password" dir="ltr" /></FormField>
    <CheckBox v-if="person" v-model="values.active" :label="t('team.active')" :hint="t('team.activeHint')" />
  </FormDialog>
</template>
