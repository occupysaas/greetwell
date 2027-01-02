<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import ContactProfile from '../contacts/ContactProfile.vue'
import TagBar from '../contacts/TagBar.vue'
import { nameOf, showTime } from '../contacts/text'
import PresentPeople from '../live/PresentPeople.vue'
import { useLive } from '../live/useLive'
import { usePresence, useVisitorTyping } from '../live/usePresence'
import { useSessionStore } from '../stores/session'
import TicketPanel from '../tickets/TicketPanel.vue'
import { internal, useTicketText, type Ticket } from '../tickets/tickets'
import AppButton from '../ui/AppButton.vue'
import ChoiceMenu from '../ui/ChoiceMenu.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import SelectInput from '../ui/SelectInput.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import type { Choice } from '../ui/search'
import { useTabs } from '../ui/tabs'
import AssignForm from './AssignForm.vue'
import ConversationAttributes from './ConversationAttributes.vue'
import MessageText from './MessageText'
import ReplyForm from './ReplyForm.vue'
import SnoozeForm from './SnoozeForm.vue'
import { clockText, isLate, useNow } from './clocks'
import { useKeys } from './keys'

// One conversation, in the large dialog. The page makes a new one of these for each id.
const props = defineProps<{ id: string; me: string; part?: string; teammates: readonly Choice[]; teams: readonly Choice[] }>()
const dirty = defineModel<boolean>('dirty', { default: false })
const emit = defineEmits<{ name: [name: string]; gone: []; step: [step: 1 | -1]; help: [] }>()
const { t } = useI18n()
const session = useSessionStore()
const mayWrite = computed(() => session.may('write_conversations'))

const { type, state: stateName, label, value, check, load: define } = useTicketText()
// Someone may have changed types or states since the page was opened.
void define()
const ticket = ref<Ticket>()
const ticketFailed = ref(false)
const kind = computed(() => type(ticket.value?.type ?? ''))
const choices = computed(() => (kind.value?.states ?? []).map(id => ({ value: id, label: stateName(id) })))
const conversation = ref<Schemas['conversation']>()
const item = ref<Schemas['InboxItem']>()
const state = ref<'loading' | 'failed' | 'missing' | 'done'>('loading')
const failed = ref(false)
const log = useTemplateRef<HTMLElement>('log')
const form = useTemplateRef('form')
let latest = 0
async function load() {
  const mine = ++latest
  const [full, row] = await Promise.all([
    api.GET('/conversations/{conversation_id}', { params: { path: { conversation_id: Number(props.id) } } }),
    api.GET('/api/greetwell/1/inbox/{id}', { params: { path: { id: props.id } } }),
  ]).catch(() => [])
  if (mine !== latest) return
  if (!full?.data || !row?.data) {
    if (full?.response.status === 404 || row?.response.status === 404) state.value = 'missing'
    // What is shown stays, if this was only a look for changes.
    else if (state.value !== 'done') state.value = 'failed'
    return
  }
  if (row.data.ticket) {
    const detail = await api.GET('/api/greetwell/1/inbox/{id}/ticket', { params: { path: { id: props.id } } }).catch(() => undefined)
    if (mine !== latest) return
    if (detail?.response.status === 404) {
      state.value = 'missing'
      return
    }
    ticketFailed.value = !detail?.data
    if (detail?.data) ticket.value = detail.data
  }
  void check([row.data.ticket, ticket.value, ...(ticket.value?.links ?? row.data.links ?? []).map(link => link.ticket)])
  const first = state.value !== 'done'
  item.value = row.data
  conversation.value = full.data
  state.value = 'done'
  emit('name', item.value.title || people.value)
  if (first) void showEnd(true)
  if (!full.data.read && mayWrite.value) void api.PUT('/conversations/{conversation_id}', { params: { path: { conversation_id: Number(props.id) } }, body: { read: true } }).catch(() => {})
  if (row.data.mentioned || row.data.notified) void api.PUT('/api/greetwell/1/inbox/{id}/seen', { params: { path: { id: props.id } } }).catch(() => {})
}
void load()
useLive((change) => change.kind === 'conversation' && change.id === props.id, load)
async function showEnd(start = false) {
  await nextTick()
  // From a search, one begins at the message that was found.
  const found = start && props.part ? [...(log.value?.children ?? [])].find((one) => (one as HTMLElement).dataset.id === props.part) : undefined
  if (found) found.scrollIntoView({ block: 'center' })
  else log.value?.lastElementChild?.scrollIntoView({ block: 'nearest' })
  // The keyboard would scroll nothing if the last conversation took the focus with it.
  if (start && !document.activeElement?.closest('dialog input, dialog textarea')) log.value?.focus({ preventScroll: true })
}

const now = useNow()
const people = computed(() => item.value?.contacts.map(nameOf).join(', ') || t('contacts.unnamed'))
type Part = Schemas['conversation_part']
/** The first message is apart from the others in the API. */
const parts = computed<Part[]>(() => {
  const c = conversation.value
  if (!c) return []
  const source = c.source
  const rest = c.conversation_parts?.conversation_parts ?? []
  if (!source?.body && !source?.attachments?.length && !source?.redacted && !source?.subject) return rest
  return [{ ...source, part_type: 'source', created_at: c.created_at } as Part, ...rest]
})
const cut = computed(() => (conversation.value?.conversation_parts?.total_count ?? 0) > (conversation.value?.conversation_parts?.conversation_parts?.length ?? 0))
const written = (p: Part) => !!p.body || !!p.attachments?.length || !!p.redacted || ['source', 'comment', 'note', 'quick_reply'].includes(p.part_type!)
// The text of an assignment is for teammates, as a note is.
const isPrivate = (p: Part) => p.part_type === 'note' || p.part_type?.startsWith('assign')
const who = (p: Part) => p.author?.name || p.author?.email || t(p.author?.type === 'admin' ? 'contacts.formerOwner' : 'contacts.unnamed')
const changes = computed(() => new Map(ticket.value?.changes.map(change => [change.part, change])))
function happened(p: Part) {
  const change = p.id ? changes.value.get(p.id) : undefined
  const name = change && p.author?.type === 'bot' ? 'Greetwell' : who(p)
  if (change?.state) {
    const field = t('inbox.state')
    const to = stateName(change.state.to)
    return change.state.from === null ? t('tickets.set', { name, field, value: to })
      : t('tickets.changed', { name, field, from: stateName(change.state.from), to })
  }
  if (change?.field) {
    const { field } = change
    const definition = kind.value?.fields.find(f => f.name === field.name)
    const what = { name, field: label(field.name) }
    if (field.to == null || field.to === '') return t('tickets.cleared', what)
    const to = value(definition, field.to)
    if (field.from == null || field.from === '') return t('tickets.set', { ...what, value: to })
    return t('tickets.changed', { ...what, from: value(definition, field.from), to })
  }
  switch (p.part_type) {
    case 'close': return t('inbox.did.close', { name })
    case 'open': return p.author?.type === 'bot' || !p.body ? t('inbox.did.open', { name }) : ''
    case 'snoozed': return t('inbox.did.snoozed', { name })
    case 'participant_added': return t('inbox.did.added', { name })
    case 'participant_removed': return t('inbox.did.removed', { name })
    case 'assignment': case 'assign_and_reopen': {
      const to = p.assigned_to
      if (!to?.id) return t('inbox.did.unassigned', { name })
      const known = (to.type === 'team' ? props.teams : props.teammates).find((o) => o.value === to.id)?.label
      return t('inbox.did.assigned', { name, to: known ?? t('contacts.formerOwner') })
    }
  }
  return ''
}
const named = (p: Part) => item.value?.mentions.filter((m) => m.part === p.id).map((m) => m.name) ?? []
const emailMeta = (p: Part) => item.value?.emailParts.find((e) => e.part === p.id)
const picture = (a: Schemas['part_attachment']) => /^image\/(png|jpeg|gif|webp)$/.test(a.content_type ?? '')
/** Files come from the site that the page is from, whatever address it has. */
const fileAddress = (a: Schemas['part_attachment']) => (URL.canParse(a.url ?? '') ? new URL(a.url!).pathname : undefined)

// Who answered since one began to write.
const since = ref<number>()
const newest = () => Math.max(0, ...parts.value.map((p) => Number(p.id)))
const replying = ref(false)
watch(replying, (yes) => (since.value = yes ? newest() : undefined))
const overtaken = computed(() => since.value === undefined ? undefined
  : parts.value.find((p) => Number(p.id) > since.value! && p.author?.type === 'admin' && p.author.id !== props.me && !isPrivate(p) && (p.body || p.attachments?.length)))
const typing = useVisitorTyping(props.id, () => parts.value.findLast((p) => written(p) && !isPrivate(p))?.id)
// The signal identifies the conversation only.
const typist = computed(() => item.value?.contacts.length === 1 && item.value.contacts[0]?.name)
const toCustomer = ref(false)
const others = usePresence(() => ({ kind: 'conversation', id: props.id }), () => replying.value, () => toCustomer.value)
function sent() {
  since.value = replying.value ? newest() : undefined
  void load().then(() => showEnd())
}

const assigning = ref(false)
const snoozing = ref(false)
const deleting = ref(false)
const manage = (body: { message_type: 'close' | 'open'; type?: 'admin' } | { message_type: 'assignment'; type: 'admin'; assignee_id: string }) =>
  api.POST('/conversations/{conversation_id}/parts', { params: { path: { conversation_id: props.id } }, body: { type: 'admin', ...body, admin_id: props.me } as Schemas['close_conversation_request'] })
const busy = ref(false)
async function act(body: Parameters<typeof manage>[0]) {
  if (busy.value) return
  busy.value = true
  const reply = await manage(body).catch(() => undefined)
  busy.value = false
  failed.value = !reply?.data
  if (reply?.data) await load()
}
const toggle = () => act({ message_type: item.value?.state === 'closed' ? 'open' : 'close' })
const remove = () => api.DELETE('/conversations/{conversation_id}', { params: { path: { conversation_id: Number(props.id) } } })
const attachConvTag = async (tagId: string) => {
  const res = await api.POST('/conversations/{conversation_id}/tags', {
    params: { path: { conversation_id: props.id } },
    body: { id: tagId, admin_id: props.me },
  })
  return !!res.data
}
const detachConvTag = async (tagId: string) => {
  const res = await api.DELETE('/conversations/{conversation_id}/tags/{tag_id}', {
    params: { path: { conversation_id: props.id, tag_id: tagId } },
    body: { admin_id: props.me },
  })
  return !!res.data
}

const tab = ref('talk')
useTabs(() => [{ key: 'talk', label: t('inbox.conversation') }, ...(session.may('see_contacts') ? [{ key: 'contact', label: t('contacts.person') }] : [])], tab)
const contact = ref('')
watch(item, (now) => {
  if (!now?.contacts.some((c) => c.id === contact.value)) contact.value = now?.contacts[0]?.id ?? ''
})
const contactDirty = ref(false)
watch([replying, contactDirty], ([a, b]) => (dirty.value = a || b))

const ready = (then: () => unknown) => () => state.value === 'done' && mayWrite.value && then()
const write = (kind: 'reply' | 'note') => ready(async () => {
  tab.value = 'talk'
  await nextTick()
  return form.value?.write(kind)
})
const pick = ready(async () => {
  tab.value = 'talk'
  await nextTick()
  form.value?.pick()
})
useKeys(1, {
  j: () => emit('step', 1),
  k: () => emit('step', -1),
  r: write('reply'),
  n: write('note'),
  q: pick,
  a: ready(() => (assigning.value = true)),
  s: ready(() => (snoozing.value = true)),
  e: ready(toggle),
  '?': () => emit('help'),
})
</script>

<template>
  <LoadingSpinner v-if="state === 'loading'" />
  <EmptyState v-else-if="state === 'missing'" :title="t('inbox.missing')" :text="t('inbox.missingText')" />
  <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <div v-else-if="conversation && item" class="grid gap-4">
    <div class="flex flex-wrap items-center gap-2">
      <p class="min-w-0 grow wrap-anywhere">
        <span class="font-bold">{{ t(`inbox.is.${item.state}`) }}</span>
        <span v-if="item.snoozedUntil" class="text-muted"> · {{ t('inbox.until', { time: showTime(item.snoozedUntil) }) }}</span>
        <span class="text-muted"> · <bdi>{{ [item.assignee?.name, item.team?.name].filter(Boolean).join(' · ') || t('inbox.unassigned') }}</bdi></span>
      </p>
      <template v-if="mayWrite">
        <AppButton v-if="item.assignee?.id !== me" @click="act({ message_type: 'assignment', type: 'admin', assignee_id: me })">{{ t('inbox.take') }}</AppButton>
        <AppButton @click="assigning = true">{{ t('inbox.assign') }}</AppButton>
        <AppButton @click="snoozing = true">{{ t('inbox.snooze') }}</AppButton>
        <AppButton :aria-busy="busy" @click="toggle">{{ item.state === 'closed' ? t('inbox.reopen') : t('inbox.close') }}</AppButton>
      </template>
      <ChoiceMenu v-if="session.may('delete_conversations')" icon="more" :label="t('contacts.more')" :options="[{ value: 'delete', label: t('action.delete') }]" @choose="deleting = true" />
    </div>
    <dl v-if="item.clocks.length" :aria-label="t('clocks.title')" class="flex flex-wrap gap-x-6 gap-y-1 text-sm" data-clocks>
      <div v-for="c in item.clocks" :key="c.kind" class="flex flex-wrap gap-x-2">
        <dt class="text-muted">{{ t(`clock.${c.kind}`) }}:</dt>
        <dd class="font-bold wrap-anywhere" :class="{ 'text-accent': isLate(c, now) || c.result === 'missed' }">{{ clockText(c, item.state, now) }}</dd>
      </div>
    </dl>
    <TagBar :tags="item.tags" :editable="mayWrite" :attach="attachConvTag" :detach="detachConvTag" @changed="load" />
    <ConversationAttributes :id="id" :values="conversation.custom_attributes ?? {}" :editable="mayWrite" @changed="load" />
    <PresentPeople :people="others" />
    <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    <TabList :label="t('inbox.conversation')" />
    <TabPanel tab="talk" class="grid gap-4">
      <TicketPanel :item="item" :ticket="ticket" :states="choices" @refresh="load" />
      <AppButton v-if="ticketFailed" @click="load">{{ t('error.retry') }}</AppButton>
      <p v-if="cut" class="text-muted">{{ t('inbox.cut') }}</p>
      <ol ref="log" tabindex="-1" class="grid gap-4 outline-none" :aria-label="t('inbox.messages')">
        <li v-for="p in parts" :key="`${p.part_type}-${p.id}`" class="grid" :data-part="p.part_type" :data-id="p.id" :data-shown="p.id === part || undefined">
          <p v-if="happened(p)" class="text-center text-sm text-muted wrap-anywhere">{{ happened(p) }} · {{ showTime(p.created_at!) }}</p>
          <div v-if="written(p)" class="max-w-[min(100%,44rem)] rounded border p-3" :class="[isPrivate(p) ? 'justify-self-end border-selected-rule bg-selected' : p.author?.type === 'admin' ? 'justify-self-end border-hair bg-tag' : 'justify-self-start border-rule', p.id === part && 'outline-3 outline-offset-2 outline-selected-rule']">
            <p class="mb-1 flex flex-wrap items-baseline gap-x-2 text-sm">
              <bdi class="font-bold wrap-anywhere">{{ who(p) }}</bdi>
              <span v-if="isPrivate(p)" class="font-bold text-selected-ink">{{ t('inbox.note') }}</span>
              <span :class="isPrivate(p) ? 'text-ink' : 'text-muted'">{{ showTime(p.created_at!) }}</span>
            </p>
            <p v-if="p.part_type === 'source' && conversation.source?.subject" dir="auto" class="mb-2 font-bold wrap-anywhere">{{ conversation.source.subject }}</p>
            <p v-if="p.redacted" class="italic">{{ t('inbox.redacted') }}</p>
            <MessageText v-if="p.body" :html="p.body" :names="p.part_type === 'note' ? named(p) : []" />
            <details v-if="emailMeta(p)?.quotedHtml" class="mt-2 border-t border-hair pt-2 text-sm" data-quoted-email>
              <summary class="cursor-pointer font-bold text-muted">{{ t('inbox.quotedText') }}</summary>
              <div class="mt-2 text-muted"><MessageText :html="emailMeta(p)!.quotedHtml!" /></div>
            </details>
            <p v-if="emailMeta(p)?.droppedFiles?.length" class="mt-2 rounded border border-hair px-2 py-1 text-sm text-muted wrap-anywhere" data-dropped-files>
              {{ t('inbox.droppedFiles', { files: emailMeta(p)!.droppedFiles!.join(', ') }) }}
            </p>
            <p v-if="emailMeta(p)?.sendError" role="alert" class="mt-2 rounded border border-accent bg-accent-soft px-2 py-1 text-sm font-bold text-accent wrap-anywhere" data-send-error>
              {{ t('inbox.emailNotSent', { reason: emailMeta(p)!.sendError }) }}
            </p>
            <ul v-if="p.metadata?.quick_reply_options?.length" class="mt-2 flex flex-wrap gap-2" :aria-label="t('inbox.choices')">
              <li v-for="o in p.metadata.quick_reply_options" :key="o.uuid" class="rounded border border-hair px-2 py-1 text-sm wrap-anywhere"><bdi>{{ o.text }}</bdi></li>
            </ul>
            <ul v-if="p.attachments?.length" class="mt-2 grid gap-2" :aria-label="t('inbox.files')">
              <li v-for="a in p.attachments" :key="a.url">
                <a :href="fileAddress(a)" target="_blank" rel="noopener" class="inline-grid min-h-6 max-w-full gap-1 underline wrap-anywhere">
                  <img v-if="picture(a)" :src="fileAddress(a)" alt="" loading="lazy" class="max-h-64 max-w-full rounded border border-hair object-contain" />
                  <bdi>{{ a.name }}</bdi>
                </a>
              </li>
            </ul>
          </div>
        </li>
      </ol>
      <div role="alert"><p v-if="overtaken" class="rounded border border-accent bg-accent-soft p-3 font-bold wrap-anywhere">{{ t('inbox.overtaken', { name: who(overtaken) }) }}</p></div>
      <div aria-live="polite">{{ typing ? (typist ? t('inbox.typing', { name: typist }) : t('inbox.visitorTyping')) : '' }}</div>
      <ReplyForm v-if="mayWrite" :id="id" ref="form" v-model:dirty="replying" v-model:to-customer="toCustomer" :internal="internal(item.ticket)" :states="choices" :goes="item.goes" @refresh="load" @sent="sent" />
    </TabPanel>
    <TabPanel v-if="session.may('see_contacts')" tab="contact" class="pt-2">
      <template v-if="tab === 'contact' || contactDirty">
        <FormField v-if="item.contacts.length > 1" :label="t('contacts.person')"><SelectInput v-model="contact" :options="item.contacts.map((c) => ({ value: c.id, label: nameOf(c) }))" /></FormField>
        <ContactProfile v-if="contact" :id="contact" v-model:dirty="contactDirty" @changed="load" @gone="load" />
      </template>
    </TabPanel>

    <AssignForm v-model:open="assigning" :item="item" :me="me" :teammates="teammates" :teams="teams" @saved="load" />
    <SnoozeForm :id="id" v-model:open="snoozing" :me="me" @saved="load" />
    <ConfirmDialog v-model:open="deleting" :title="t('inbox.deleteTitle')" :text="t('inbox.deleteText')" :action="t('action.delete')" :act="remove" @done="emit('gone')" />
  </div>
</template>
