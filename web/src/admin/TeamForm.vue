<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { useTeammates } from '../contacts/choices'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import PickSeveral from '../ui/PickSeveral.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'

// Adds a team, or changes `team`.
const props = defineProps<{ team?: Schemas['team'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const teammates = useTeammates()
const people = computed(() => teammates.value.map((a) => ({ value: a!.id!, label: `${a!.name} (${a!.email})` })))

const values = reactive({ name: '', distribution: 'manual', most: '', members: [] as string[] })
let before = ''
const problems = ref<{ name?: string; most?: string }>({})
watch(open, (shown) => {
  if (!shown) return
  const team = props.team
  Object.assign(values, { name: team?.name ?? '', distribution: team?.distribution_method ?? 'manual', most: String(team?.assignment_limit ?? ''), members: (team?.admin_ids ?? []).map(String) })
  before = JSON.stringify(values)
  problems.value = {}
}, { immediate: true })
const dirty = computed(() => JSON.stringify(values) !== before)
const ways = computed(() => (['manual', 'round_robin', 'load_balanced'] as const).map((value) => ({ value, label: t(`shares.${value}`) })))

function save() {
  problems.value = {}
  const most = values.distribution === 'load_balanced' ? values.most.trim() : ''
  if (!values.name.trim()) problems.value.name = t('companies.nameMissing')
  if (most && !(/^\d+$/.test(most) && Number(most) >= 1 && Number(most) <= 1000)) problems.value.most = t('team.mostWrong')
  if (Object.keys(problems.value).length) return
  const body = { name: values.name.trim(), distribution: values.distribution as Schemas['TeamChange']['distribution'], most: most ? Number(most) : null, members: values.members }
  return props.team
    ? api.PUT('/api/greetwell/1/teams/{id}', { params: { path: { id: props.team.id! } }, body })
    : api.POST('/api/greetwell/1/teams', { body })
}
function refused(status: number) {
  if (status === 409) problems.value.name = t('team.teamExists')
  return status === 409
}
</script>

<template>
  <FormDialog v-model:open="open" :title="team ? t('team.editTeam') : t('team.addTeam')" :dirty="dirty" :save="save" :refused="refused" @saved="emit('saved')">
    <FormField :label="t('contacts.name')" :error="problems.name"><TextInput v-model="values.name" autocomplete="off" maxlength="100" dir="auto" /></FormField>
    <FormField :label="t('team.shares')" :hint="t('team.sharesHint')"><SelectInput v-model="values.distribution" :options="ways" /></FormField>
    <FormField v-if="values.distribution === 'load_balanced'" :label="t('team.most')" :hint="t('team.mostHint')" :error="problems.most"><TextInput v-model="values.most" autocomplete="off" inputmode="numeric" dir="ltr" /></FormField>
    <PickSeveral v-model="values.members" :label="t('team.members')" :options="people" />
  </FormDialog>
</template>
