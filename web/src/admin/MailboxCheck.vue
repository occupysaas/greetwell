<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showTime } from '../contacts/text'
import AppButton from '../ui/AppButton.vue'

const props = defineProps<{ mailbox: Schemas['Mailbox'], revision: number }>()
const emit = defineEmits<{ checked: [mailbox: Schemas['Mailbox'], revision: number] }>()
const { t } = useI18n()
const check = computed(() => props.mailbox.check)
const details = useId()
const expanded = ref(false)
const busy = ref(false)
const error = ref('')
const starter = 'v=DMARC1; p=none'
const copyMessage = ref('')

async function start() {
  if (busy.value) return
  const revision = props.revision
  busy.value = true
  error.value = ''
  const res = await api.POST('/api/greetwell/1/mailboxes/{id}/check', { params: { path: { id: props.mailbox.id } } }).catch(() => undefined)
  busy.value = false
  if (res?.data) emit('checked', res.data, revision)
  else error.value = res?.response.status === 429 ? 'mailCheck.limit' : 'mailCheck.error'
}

async function copy() {
  try {
    await navigator.clipboard.writeText(starter)
    copyMessage.value = 'mailCheck.copied'
  } catch {
    copyMessage.value = 'mailCheck.copyFailed'
  }
}

const result = computed(() => {
  if (!check.value) return t('mailCheck.new')
  const code = check.value.result
  return t(['waiting', 'ready', 'attention', 'incomplete'].includes(code) ? `mailCheck.${code}` : 'mailCheck.unknown')
})

watch(() => check.value?.started_at, () => { copyMessage.value = '' })

const states = {
  letter: { arrived: 'fine', waiting: 'waitingWord', lost: 'problem', refused: 'problem', not_sent: 'notSent' },
  signature: { pending: 'unchecked', ok: 'fine', missing: 'problem', invalid: 'problem', other_domain: 'problem', unknown: 'unchecked' },
  spf: { pending: 'checking', unknown: 'unchecked', missing: 'advice', ok: 'fine', several: 'problem', anyone: 'problem' },
  dmarc: { pending: 'checking', unknown: 'unchecked', missing: 'advice', ok: 'fine', several: 'problem' },
  mx: { pending: 'checking', unknown: 'unchecked', missing: 'problem', ok: 'fine', address_only: 'advice', refuses_mail: 'problem' },
}
type Row = keyof typeof states

function sentence(key: Row, state: string) {
  if (!Object.hasOwn(states[key], state)) return t('mailCheck.future')
  if (key === 'letter' && state === 'not_sent') {
    const reason = check.value!.letter.reason
    if (['disabled', 'no_server', 'failed'].includes(reason)) return t(`mailCheck.${reason}`)
  }
  if (key !== 'signature' && (state === 'pending' || state === 'unknown')) return t(`mailCheck.record_${state}`)
  return t(`mailCheck.${key}_${state}`)
}

const rows = computed(() => {
  const c = check.value
  if (!c) return []
  return (Object.keys(states) as Row[]).map(key => {
    const item = c[key]
    const words: Record<string, string> = states[key]
    const word = Object.hasOwn(words, item.state) ? words[item.state] : 'unknown'
    return {
      key, word, text: sentence(key, item.state),
      record: 'name' in item ? item : undefined,
      detail: 'detail' in item ? item.detail : '',
    }
  })
})

const warn = computed(() => check.value && ['reject', 'quarantine'].includes(check.value.dmarc.policy)
  && ['missing', 'invalid', 'other_domain'].includes(check.value.signature.state))
</script>

<template>
  <div class="min-w-0 basis-full wrap-anywhere">
    <div class="flex flex-wrap items-center gap-2">
      <p role="status" aria-atomic="true" class="font-bold">
        <span class="sr-only">{{ mailbox.name }}: </span>{{ result }}
        <span v-if="check" class="text-sm font-normal text-muted"> · {{ showTime(check.started_at) }}</span>
      </p>
      <AppButton :aria-label="`${t('mailCheck.start')}: ${mailbox.name}`" :aria-busy="busy" @click="start">
        {{ busy ? t('state.loading') : t('mailCheck.start') }}
      </AppButton>
      <AppButton
        :disabled="!check"
        :aria-label="`${t('mailCheck.details')}: ${mailbox.name}`"
        :aria-expanded="check ? expanded : undefined"
        :aria-controls="check ? details : undefined"
        @click="expanded = !expanded"
      >
        {{ t('mailCheck.details') }}
      </AppButton>
    </div>
    <p v-if="error" role="alert" class="font-bold text-accent">{{ t(error) }}</p>
    <ul v-if="check" v-show="expanded" :id="details" class="mt-2 divide-y divide-hair">
      <li v-for="row in rows" :key="row.key" class="space-y-1 py-3">
        <p class="flex flex-wrap items-center gap-2 font-bold">
          {{ t(`mailCheck.${row.key}`) }}
          <span class="rounded bg-tag px-2 py-0.5 text-sm" :class="{ 'text-accent': row.word === 'problem' }">{{ t(`mailCheck.${row.word}`) }}</span>
        </p>
        <p v-if="row.key === 'dmarc' && warn" class="max-w-prose font-bold">{{ t('mailCheck.warn') }}</p>
        <p class="max-w-prose">{{ row.text }}</p>
        <p v-if="row.key === 'spf'" class="max-w-prose">{{ t('mailCheck.sender') }}</p>
        <p v-if="row.key === 'signature' && check.signature.domain"><bdi dir="ltr">{{ check.signature.domain }}</bdi></p>
        <p v-if="row.detail" class="text-sm text-muted"><bdi>{{ row.detail }}</bdi></p>
        <template v-if="row.record">
          <p class="text-sm">{{ t('mailCheck.place') }} <bdi dir="ltr" class="font-mono">{{ row.record.name }}</bdi></p>
          <p class="text-sm">{{ t('mailCheck.found') }} <bdi dir="ltr" class="font-mono whitespace-pre-wrap">{{ row.record.found || '—' }}</bdi></p>
          <div v-if="row.key === 'dmarc' && row.record.state === 'missing'" class="flex flex-wrap items-center gap-2">
            <code dir="ltr">{{ starter }}</code>
            <AppButton @click="copy">{{ t('mailCheck.copy') }}</AppButton>
            <span role="status">{{ copyMessage && t(copyMessage) }}</span>
          </div>
        </template>
      </li>
    </ul>
  </div>
</template>
