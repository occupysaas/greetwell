<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import SearchInput from '../ui/SearchInput.vue'
import SelectInput from '../ui/SelectInput.vue'
import type { Choice } from '../ui/search'

const props = defineProps<{ item: Schemas['InboxItem']; me: string; teammates: readonly Choice[]; teams: readonly Choice[] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const values = reactive({ person: '0', team: '0' })
const before = ref({ person: '0', team: '0' })
const problem = ref('')
watch(open, (shown) => {
  if (!shown) return
  before.value = { person: props.item.assignee?.id ?? '0', team: props.item.team?.id ?? '0' }
  Object.assign(values, before.value)
  problem.value = ''
}, { immediate: true })
const dirty = computed(() => values.person !== before.value.person || values.team !== before.value.team)
const people = computed(() => [{ value: '0', label: t('inbox.nobody') }, ...props.teammates])
const groups = computed(() => [{ value: '0', label: t('inbox.noTeam') }, ...props.teams])
const send = (type: 'admin' | 'team', to: string) => api.POST('/conversations/{conversation_id}/parts', {
  params: { path: { conversation_id: props.item.id } },
  body: { message_type: 'assignment', type, admin_id: props.me, assignee_id: to },
})
/** First the team: it may give the conversation to someone, unless a person was chosen. */
async function assign() {
  const { person, team } = values
  const byTeam = team !== before.value.team ? await send('team', team) : undefined
  if (byTeam && !byTeam.response.ok) return byTeam
  if (person === before.value.person && byTeam) return byTeam
  return send('admin', person)
}
function save() {
  problem.value = ''
  return assign()
}
function refused(status: number) {
  if (status === 400) problem.value = t('inbox.cantTake')
  return status === 400
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('inbox.assign')" :dirty="dirty" :save="save" :refused="refused" @saved="emit('saved')">
    <FormField :label="t('inbox.team')" :hint="t('inbox.teamHint')"><SelectInput v-model="values.team" :options="groups" /></FormField>
    <FormField :label="t('inbox.assignee')" :error="problem"><SearchInput v-model="values.person" :options="people" /></FormField>
  </FormDialog>
</template>
