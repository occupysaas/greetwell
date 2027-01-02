<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showTime } from '../contacts/text'
import AppButton from '../ui/AppButton.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import SelectInput from '../ui/SelectInput.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import { useCursorList } from '../ui/cursorList'
import { useTabs } from '../ui/tabs'
import MailboxCheck from './MailboxCheck.vue'
import MailboxForm from './MailboxForm.vue'

// Email mailboxes and administrator audit view of ignored inbound emails.
const { t } = useI18n()
const tab = ref<string>('mailboxes')
useTabs(() => [
  { key: 'mailboxes', label: t('email.mailboxes') },
  { key: 'ignored', label: t('email.ignored') },
], tab)

const mailboxes = shallowRef<Schemas['Mailbox'][]>([])
const state = ref<'loading' | 'failed' | 'done'>('loading')

const revision = ref(0)
async function loadMailboxes() {
  revision.value++
  state.value = 'loading'
  const res = await api.GET('/api/greetwell/1/mailboxes').catch(() => undefined)
  mailboxes.value = res?.data?.mailboxes ?? []
  state.value = res?.data ? 'done' : 'failed'
}
onMounted(loadMailboxes)

async function checked(updated: Schemas['Mailbox'], before: number) {
  const changed = before !== revision.value
  // A list request started before this check may still be on its way.
  const mine = ++revision.value
  // Read the list without hiding it, so focus and open details stay.
  const res = changed ? await api.GET('/api/greetwell/1/mailboxes').catch(() => undefined) : undefined
  if (mine !== revision.value) return
  // Without a new list, never put an old address back.
  const same = (mb: Schemas['Mailbox']) => mb.id === updated.id
    && (!changed || mb.address === updated.address && mb.reply_domain === updated.reply_domain)
  mailboxes.value = res?.data?.mailboxes ?? mailboxes.value.map(mb => same(mb) ? { ...mb, check: updated.check } : mb)
}

// A problem with one record can hide a waiting letter in the overall result.
const deadline = computed(() => Math.max(0, ...mailboxes.value.map(({ check }) => {
  if (!check) return 0
  const pending = [check.spf, check.dmarc, check.mx].some(record => record.state === 'pending')
  return check.letter.state === 'waiting' || pending ? (check.started_at + 900) * 1000 : 0
})))

watch([deadline, tab, state], ([until, active, loaded], _, cleanup) => {
  if (!until || active !== 'mailboxes' || loaded !== 'done') return
  const controller = new AbortController()
  let refreshing = false
  let failures = 0
  // Allow a full wait from the first read, even when the clocks disagree.
  let remaining = 15 * 60 / 5 + 3
  async function refresh(scheduled: boolean) {
    if (document.visibilityState !== 'visible' || refreshing || controller.signal.aborted) return
    refreshing = true
    const before = revision.value
    const res = await api.GET('/api/greetwell/1/mailboxes', { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(20_000)]) }).catch(() => undefined)
    refreshing = false
    if (controller.signal.aborted || before !== revision.value) return
    if (res?.data) {
      failures = 0
      revision.value++
      mailboxes.value = res.data.mailboxes
    } else if (Date.now() >= until) {
      failures++
    }
    // Coming back to the tab reads once more without using up the wait.
    if (scheduled) remaining--
    if (remaining <= 0 || failures >= 3) window.clearInterval(timer)
  }
  const timer = window.setInterval(() => refresh(true), 5000)
  const shown = () => refresh(false)
  document.addEventListener('visibilitychange', shown)
  cleanup(() => {
    controller.abort()
    window.clearInterval(timer)
    document.removeEventListener('visibilitychange', shown)
  })
})

const freshToken = shallowRef<Schemas['MailboxWithToken']>()
const newMailbox = ref(false)
const copied = ref(false)
async function copyToken() {
  if (!freshToken.value) return
  await navigator.clipboard?.writeText(freshToken.value.ingest_token).catch(() => undefined)
  copied.value = true
}

const editing = ref(false)
const chosen = shallowRef<Schemas['Mailbox']>()
const deleting = ref(false)
const rotating = ref(false)

function openForm(mb?: Schemas['Mailbox']) {
  chosen.value = mb
  editing.value = true
}
function askDelete(mb: Schemas['Mailbox']) {
  chosen.value = mb
  deleting.value = true
}
function askRotate(mb: Schemas['Mailbox']) {
  chosen.value = mb
  rotating.value = true
}
function showToken(created: Schemas['MailboxWithToken'], isNew: boolean) {
  newMailbox.value = isNew
  freshToken.value = created
  copied.value = false
}

const removeMailbox = () => api.DELETE('/api/greetwell/1/mailboxes/{id}', { params: { path: { id: chosen.value!.id } } })
async function rotateMailboxToken() {
  const res = await api.POST('/api/greetwell/1/mailboxes/{id}/rotate-token', { params: { path: { id: chosen.value!.id } } })
  if (res.data) showToken(res.data, false)
  return res
}

const allReasons: Schemas['IgnoredEmailReason'][] = [
  'auto_submitted',
  'precedence',
  'bounce',
  'notification_reply',
  'self_sender',
  'blocked_contact',
  'empty_body',
  'parse_error',
]
const reasonFilter = ref('')
const reasonOptions = computed(() => [
  { value: '', label: t('email.allReasons') },
  ...allReasons.map((value) => ({ value, label: t(`ignoredReason.${value}`) })),
])

const ignored = useCursorList<Schemas['IgnoredEmail']>(async (cursor) => {
  const { data } = await api.GET('/api/greetwell/1/mailboxes/ignored', {
    params: {
      query: {
        ...(reasonFilter.value && { reason: reasonFilter.value as Schemas['IgnoredEmailReason'] }),
        ...(cursor && { cursor }),
      },
    },
  })
  return data && { results: data.ignored_emails, _links: { next: data.next ?? undefined } }
})
watch([tab, reasonFilter], ([active]) => {
  if (active === 'ignored') void ignored.restart()
}, { immediate: true })
</script>

<template>
  <PageHeader :title="t('email.title')">
    <AppButton v-if="tab === 'mailboxes'" variant="primary" @click="openForm()">{{ t('email.addMailbox') }}</AppButton>
  </PageHeader>
  <TabList :label="t('email.title')" />

  <TabPanel tab="mailboxes" class="pt-4">
    <section v-if="freshToken" role="status" class="mb-4 border-2 border-accent p-4" data-ingest-token>
      <p class="font-bold">{{ t('email.tokenShownOnce', { address: freshToken.address }) }}</p>
      <p class="mt-2 font-mono text-sm break-all"><bdi dir="ltr">{{ freshToken.ingest_token }}</bdi></p>
      <p class="mt-1 text-sm text-muted wrap-anywhere">
        {{ t('email.inboundEndpoint') }}:
        <code dir="ltr">/api/greetwell/1/mailboxes/{{ freshToken.id }}/inbound</code>
      </p>
      <p v-if="newMailbox" class="mt-2">{{ t('mailCheck.next') }}</p>
      <div class="mt-3 flex flex-wrap gap-2">
        <AppButton @click="copyToken">{{ copied ? t('email.tokenCopied') : t('email.copyToken') }}</AppButton>
        <AppButton @click="freshToken = undefined">{{ t('email.dismissToken') }}</AppButton>
      </div>
    </section>

    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')">
      <AppButton @click="loadMailboxes">{{ t('error.retry') }}</AppButton>
    </EmptyState>
    <EmptyState v-else-if="!mailboxes.length" :title="t('email.noMailboxes')" :text="t('email.noMailboxesText')">
      <AppButton variant="primary" @click="openForm()">{{ t('email.addMailbox') }}</AppButton>
    </EmptyState>
    <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('email.mailboxes')">
      <li v-for="mb in mailboxes" :key="mb.id" class="flex flex-wrap items-center gap-x-3 gap-y-2 px-2 py-3" data-mailbox>
        <div class="min-w-0 grow">
          <p class="font-bold wrap-anywhere"><bdi>{{ mb.name }}</bdi></p>
          <p class="text-muted wrap-anywhere"><bdi dir="ltr">{{ mb.address }}</bdi></p>
          <p class="text-sm text-muted wrap-anywhere">
            {{ t('email.handoffSummary', { seconds: mb.handoff_delay_seconds }) }}
            <template v-if="mb.reply_domain"> · <bdi dir="ltr">{{ mb.reply_domain }}</bdi></template>
          </p>
        </div>
        <span v-if="mb.is_default" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('email.defaultBadge') }}</span>
        <span v-if="!mb.enabled" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('email.disabledBadge') }}</span>
        <AppButton :aria-label="`${t('action.edit')}: ${mb.name}`" @click="openForm(mb)">{{ t('action.edit') }}</AppButton>
        <AppButton :aria-label="`${t('email.rotateToken')}: ${mb.name}`" @click="askRotate(mb)">{{ t('email.rotateToken') }}</AppButton>
        <AppButton variant="danger" :aria-label="`${t('action.delete')}: ${mb.name}`" @click="askDelete(mb)">{{ t('action.delete') }}</AppButton>
        <MailboxCheck :mailbox="mb" :revision="revision" @checked="checked" />
      </li>
    </ul>
  </TabPanel>

  <TabPanel tab="ignored" class="pt-4">
    <p class="mb-4 max-w-prose text-muted">{{ t('email.ignoredText') }}</p>
    <div class="mb-4 max-w-sm">
      <FormField :label="t('email.filterReason')">
        <SelectInput v-model="reasonFilter" :options="reasonOptions" />
      </FormField>
    </div>
    <LoadingSpinner v-if="ignored.state === 'loading'" />
    <EmptyState v-else-if="ignored.state === 'failed'" :title="t('error.title')" :text="t('error.text')">
      <AppButton @click="ignored.reload()">{{ t('error.retry') }}</AppButton>
    </EmptyState>
    <EmptyState v-else-if="!ignored.items.length" :title="t('email.noIgnored')" :text="t('email.noIgnoredText')" />
    <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('email.ignored')">
      <li v-for="item in ignored.items" :key="item.id" class="px-2 py-3 wrap-anywhere" :data-ignored-reason="item.reason">
        <div class="flex flex-wrap items-center gap-2">
          <span class="rounded bg-tag px-2 py-0.5 text-sm font-bold">{{ t(`ignoredReason.${item.reason}`) }}</span>
          <span class="font-bold"><bdi>{{ item.subject || t('email.noSubject') }}</bdi></span>
        </div>
        <p class="mt-1 text-sm text-muted">
          <bdi dir="ltr">{{ item.from_address || '—' }}</bdi>
          <template v-if="item.to_address"> → <bdi dir="ltr">{{ item.to_address }}</bdi></template>
          · {{ showTime(item.created_at) }}
        </p>
        <p v-if="item.detail" class="mt-1 text-sm"><bdi>{{ item.detail }}</bdi></p>
      </li>
    </ul>
    <ListPager :list="ignored" />
  </TabPanel>

  <MailboxForm v-model:open="editing" :mailbox="chosen" @saved="loadMailboxes" @created="showToken($event, true)" />
  <ConfirmDialog
    v-model:open="deleting"
    :title="t('email.deleteTitle')"
    :text="t('email.deleteText', { address: chosen?.address ?? '' })"
    :action="t('action.delete')"
    :act="removeMailbox"
    @done="loadMailboxes"
  />
  <ConfirmDialog
    v-model:open="rotating"
    :title="t('email.rotateTitle')"
    :text="t('email.rotateText', { address: chosen?.address ?? '' })"
    :action="t('email.rotateToken')"
    :act="rotateMailboxToken"
    @done="loadMailboxes"
  />
</template>
