<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import CheckBox from '../ui/CheckBox.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import TextInput from '../ui/TextInput.vue'

// Add or edit a support email mailbox.
const props = defineProps<{ mailbox?: Schemas['Mailbox'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: []; created: [mailbox: Schemas['MailboxWithToken']] }>()
const { t } = useI18n()

const values = reactive({
  name: '',
  address: '',
  replyDomain: '',
  handoffDelay: '120',
  enabled: true,
  isDefault: false,
})
const errors = reactive({ name: '', address: '', replyDomain: '', handoffDelay: '' })
let before = ''

watch(open, (shown) => {
  if (!shown) return
  const m = props.mailbox
  Object.assign(values, m
    ? { name: m.name, address: m.address, replyDomain: m.reply_domain, handoffDelay: String(m.handoff_delay_seconds), enabled: m.enabled, isDefault: m.is_default }
    : { name: '', address: '', replyDomain: '', handoffDelay: '120', enabled: true, isDefault: false })
  before = JSON.stringify(values)
  Object.assign(errors, { name: '', address: '', replyDomain: '', handoffDelay: '' })
}, { immediate: true })

const dirty = computed(() => JSON.stringify(values) !== before)
let lastFields: Record<string, string> | undefined

function validHostname(host: string) {
  if (!host || host.length > 253 || !host.includes('.') || host.startsWith('.') || host.endsWith('.')) return false
  return host.split('.').every((label) => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label))
}

function save() {
  Object.assign(errors, { name: '', address: '', replyDomain: '', handoffDelay: '' })
  lastFields = undefined
  const name = values.name.trim()
  const address = values.address.trim().toLowerCase()
  const replyDomain = values.replyDomain.trim().toLowerCase()
  const delayText = values.handoffDelay.trim()
  const delay = /^\d+$/.test(delayText) ? Number(delayText) : -1
  if (!name) errors.name = t('email.nameRequired')
  if (!/^[^\s@<>()]+@[^\s@<>()]+\.[^\s@<>()]+$/.test(address)) errors.address = t('email.addressInvalid')
  if (replyDomain && !validHostname(replyDomain)) errors.replyDomain = t('email.replyDomainInvalid')
  if (delay < 0 || delay > 86400) errors.handoffDelay = t('email.delayInvalid')
  if (errors.name || errors.address || errors.replyDomain || errors.handoffDelay) return

  const body: Schemas['MailboxInput'] = {
    name,
    address,
    reply_domain: replyDomain,
    enabled: values.enabled,
    is_default: values.isDefault,
    handoff_delay_seconds: delay,
  }
  const req = props.mailbox
    ? api.PUT('/api/greetwell/1/mailboxes/{id}', { params: { path: { id: props.mailbox.id } }, body })
    : api.POST('/api/greetwell/1/mailboxes', { body })
  return req.then((res) => {
    if ('data' in res && res.data && !props.mailbox) emit('created', res.data as Schemas['MailboxWithToken'])
    if (res.error && typeof res.error === 'object' && 'error' in res.error) {
      lastFields = res.error.error?.fields
    }
    return res
  })
}

function refused(status: number) {
  if (status !== 400 || !lastFields) return false
  let mapped = false
  if (lastFields.name) { errors.name = t('email.nameRequired'); mapped = true }
  if (lastFields.address) {
    errors.address = lastFields.address.includes('already exists') ? t('email.addressConflict') : t('email.addressInvalid')
    mapped = true
  }
  if (lastFields.reply_domain) { errors.replyDomain = t('email.replyDomainInvalid'); mapped = true }
  if (lastFields.handoff_delay_seconds) { errors.handoffDelay = t('email.delayInvalid'); mapped = true }
  return mapped
}
</script>

<template>
  <FormDialog v-model:open="open" :title="mailbox ? t('email.editMailbox') : t('email.addMailbox')" :dirty="dirty" :save="save" :refused="refused" @saved="emit('saved')">
    <FormField :label="t('email.name')" :error="errors.name">
      <TextInput v-model="values.name" autocomplete="off" maxlength="200" required />
    </FormField>
    <FormField :label="t('email.address')" :hint="t('email.addressHint')" :error="errors.address">
      <TextInput v-model="values.address" type="email" autocomplete="off" maxlength="254" required />
    </FormField>
    <FormField :label="t('email.replyDomain')" :hint="t('email.replyDomainHint')" :error="errors.replyDomain">
      <TextInput v-model="values.replyDomain" autocomplete="off" maxlength="253" />
    </FormField>
    <FormField :label="t('email.handoffDelay')" :hint="t('email.handoffDelayHint')" :error="errors.handoffDelay">
      <TextInput v-model="values.handoffDelay" inputmode="numeric" autocomplete="off" maxlength="5" />
    </FormField>
    <CheckBox v-model="values.enabled" :label="t('email.enabled')" :hint="t('email.enabledHint')" />
    <CheckBox v-model="values.isDefault" :label="t('email.isDefault')" :hint="t('email.isDefaultHint')" />
  </FormDialog>
</template>
