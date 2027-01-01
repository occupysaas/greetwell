<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { useLive } from '../live/useLive'
import AppButton from '../ui/AppButton.vue'
import CheckBox from '../ui/CheckBox.vue'
import FormField from '../ui/FormField.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import SelectInput from '../ui/SelectInput.vue'
import { popups, turnOff, turnOn } from './popups'

// What one hears about, and how. It is saved at once.
type Settings = Schemas['NotificationSettings']
const { t } = useI18n()
const settings = ref<Settings>()
const kinds = computed(() => (['assignment', 'mention', 'message', 'unassigned', 'due', 'flood'] as const).filter((kind) => settings.value?.choices[kind]))
const options = computed(() => (['all', 'list', 'off'] as const).map((value) => ({ value, label: t(`noticeChoice.${value}`) })))
const state = ref<'loading' | 'failed' | 'done'>('loading')
const failed = ref(false)
let latest = 0
async function load() {
  const mine = latest
  const { data } = await api.GET('/api/greetwell/1/notification-settings').catch(() => ({ data: undefined }))
  if (mine !== latest || (!data && settings.value)) return
  if (data) settings.value = data
  state.value = data ? 'done' : 'failed'
}
void load()
// A notification can mean the administrator role changed while this page was open.
useLive((change) => change.kind === 'notification', load)
async function save(body: Schemas['NotificationSettingsChange']) {
  const mine = ++latest
  // Shown at once, so that the controls go back if this fails.
  const now = settings.value!
  settings.value = { ...now, emails: body.emails ?? now.emails, choices: { ...now.choices, ...body.choices } }
  const { data } = await api.PUT('/api/greetwell/1/notification-settings', { body }).catch(() => ({ data: undefined }))
  if (mine !== latest) return
  failed.value = !data
  if (data) settings.value = data
  else await load()
}
</script>

<template>
  <section class="mt-8 max-w-prose">
    <h2 class="mb-2 text-xl">{{ t('notices.title') }}</h2>
    <LoadingSpinner v-if="state === 'loading'" />
    <div v-else-if="settings" class="grid gap-4">
      <FormField v-for="kind in kinds" :key="kind" :label="t(`noticeKind.${kind}`)" :hint="kind === 'unassigned' ? t('notices.unassignedHint') : kind === 'due' ? t('notices.dueHint') : undefined">
        <SelectInput :model-value="settings.choices[kind]" :options="options" @update:model-value="save({ choices: { [kind]: $event as Schemas['NotificationChoice'] } })" />
      </FormField>
      <CheckBox v-if="settings.canEmail" :model-value="settings.emails" :label="t('notices.emails')" :hint="t('notices.emailsHint')" @update:model-value="save({ emails: $event })" />
      <p v-else class="text-muted">{{ t('notices.noEmail') }}</p>
    </div>
    <div role="alert"><p v-if="failed || state === 'failed'" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    <h3 class="mt-6 mb-1 font-bold">{{ t('notices.popups') }}</h3>
    <p class="mb-2 text-muted">{{ popups === 'never' ? t('notices.popupsNever') : popups === 'blocked' ? t('notices.popupsBlocked') : t('notices.popupsHint') }}</p>
    <AppButton v-if="popups === 'off'" @click="turnOn">{{ t('notices.popupsOn') }}</AppButton>
    <AppButton v-else-if="popups === 'on'" @click="turnOff">{{ t('notices.popupsOff') }}</AppButton>
  </section>
</template>
