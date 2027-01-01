<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { focusError } from '../app/focus'
import { useUnsaved } from '../app/unsaved'
import PresentPeople from '../live/PresentPeople.vue'
import { useLive } from '../live/useLive'
import { usePresence } from '../live/usePresence'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import ChoiceMenu from '../ui/ChoiceMenu.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import IconButton from '../ui/IconButton.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import TextArea from '../ui/TextArea.vue'
import AttachDialog from './AttachDialog.vue'
import BlockDialog from './BlockDialog.vue'
import ContactForm from './ContactForm.vue'
import ContactMarks from './ContactMarks.vue'
import TicketForm from '../tickets/TicketForm.vue'
import { useTickets } from '../tickets/tickets'
import ExportDialog from './ExportDialog.vue'
import PersonAvatar from './PersonAvatar.vue'
import TagBar from './TagBar.vue'
import { attributeFacts, useAttributes, type Values } from './attributes'
import { useTeammates } from './choices'
import { companyName, nameOf, noteHTML, noteText, showDate, showTime } from './text'

// Who someone is. In a dialog, and in a tab of a conversation. `changed` says
// that lists should load again, and `gone` that the contact was deleted or merged into
// another one.
const props = defineProps<{ id: string }>()
const dirty = defineModel<boolean>('dirty', { default: false })
const emit = defineEmits<{ changed: []; gone: [into?: string]; name: [name: string] }>()
const { t } = useI18n()
const session = useSessionStore()
const settings = useTickets(session.user?.access.conversations !== 'none')
const creatingTicket = ref(false)
const created = ref('')
watch(() => props.id, () => {
  creatingTicket.value = false
  created.value = ''
})
const teammates = useTeammates()

const contact = ref<Schemas['contact']>()
const details = ref<Schemas['ContactDetails']>()
const companies = ref<Schemas['company'][]>([])
const notes = ref<Schemas['note'][]>([])
const tags = ref<Schemas['tag'][]>([])
const segments = ref<Schemas['segment'][]>([])
const older = ref<string>()
const state = ref<'loading' | 'failed' | 'missing' | 'done'>('loading')
let latest = 0
async function load() {
  const mine = ++latest
  const path = { contact_id: props.id }
  const replies = await Promise.all([
    api.GET('/contacts/{contact_id}', { params: { path } }),
    api.GET('/api/greetwell/1/contacts/{id}', { params: { path: { id: props.id } } }),
    api.GET('/contacts/{contact_id}/companies', { params: { path, query: { per_page: 150 } } }),
    api.GET('/contacts/{contact_id}/notes', { params: { path, query: { per_page: 50 } } }),
    api.GET('/contacts/{contact_id}/tags', { params: { path } }),
    api.GET('/contacts/{contact_id}/segments', { params: { path } }),
  ]).catch(() => undefined)
  if (mine !== latest) return
  if (!replies?.every((r) => r.data)) {
    if (replies?.[0].response.status === 404) state.value = 'missing'
    // What is shown stays, if this was only a look for changes.
    else if (state.value !== 'done') state.value = 'failed'
    return
  }
  contact.value = replies[0].data
  details.value = replies[1].data
  companies.value = replies[2].data!.companies ?? []
  const newest = replies[3].data!.data ?? []
  tags.value = replies[4].data!.data ?? []
  segments.value = replies[5].data!.data ?? []
  // Older notes that were asked for stay. Notes never change.
  const more = state.value === 'done' && notes.value.length > newest.length
  notes.value = more ? [...newest, ...notes.value.filter((n) => !newest.some((m) => m.id === n.id))] : newest
  if (!more) older.value = replies[3].data!.pages?.next?.starting_after ?? undefined
  state.value = 'done'
  emit('name', nameOf(contact.value!))
}
watch(() => props.id, () => {
  blocking.value = undefined
  state.value = 'loading'
  text.value = ''
  void load()
})
void load()
useLive((change) => change.kind === 'contact' && change.id === props.id, load)
async function again() {
  await load()
  emit('changed')
}
async function showOlder() {
  const { data } = await api.GET('/contacts/{contact_id}/notes', { params: { path: { contact_id: props.id }, query: { per_page: 50, starting_after: older.value } } }).catch(() => ({ data: undefined }))
  failed.value = !data
  if (!data) return
  notes.value = [...notes.value, ...(data.data ?? [])]
  older.value = data.pages?.next?.starting_after ?? undefined
}

const { attributes, load: loadAttributes } = useAttributes('contact')
void loadAttributes()
const facts = computed(() => {
  const c = contact.value
  if (!c) return []
  const owner = c.owner_id ? (teammates.value.find((a) => a!.id === String(c.owner_id))?.name ?? t('contacts.formerOwner')) : undefined
  return [
    { label: t('contacts.email'), value: c.email, href: c.email && `mailto:${c.email}` },
    { label: t('contacts.phone'), value: c.phone, href: c.phone && `tel:${c.phone.replace(/[^\d+]/g, '')}` },
    { label: t('contacts.owner'), value: owner },
    { label: t('contacts.externalId'), value: c.external_id },
    { label: t('contacts.signedUp'), value: c.signed_up_at && showDate(c.signed_up_at) },
    { label: t('contacts.lastSeen'), value: c.last_seen_at && showTime(c.last_seen_at) },
    { label: t('contacts.added'), value: c.created_at && showDate(c.created_at) },
    { label: t('contacts.noEmail'), value: c.unsubscribed_from_emails && t('contacts.yes') },
    ...attributeFacts(attributes.value, (c.custom_attributes ?? {}) as Values),
  ].filter((f) => f.value)
})

const attachTag = async (tagId: string) => {
  const res = await api.POST('/contacts/{contact_id}/tags', { params: { path: { contact_id: props.id } }, body: { id: tagId } })
  return !!res.data
}
const detachTag = async (tagId: string) => {
  const res = await api.DELETE('/contacts/{contact_id}/tags/{tag_id}', { params: { path: { contact_id: props.id, tag_id: tagId } } })
  return !!res.data
}

const blocking = ref<'block' | 'network'>()
const editing = ref(false)
const attaching = ref(false)
const deleting = ref(false)
const exporting = ref(false)
const goes = ref<{ conversations: number; shared: number; keptTickets?: number }>({ conversations: 0, shared: 0 })
/** One sees what goes before one can agree. */
async function askDelete() {
  const { data } = await api.GET('/api/greetwell/1/contacts/{id}/deletion', { params: { path: { id: props.id } } }).catch(() => ({ data: undefined }))
  failed.value = !data
  if (!data) return
  goes.value = data
  deleting.value = true
}
const failed = ref(false)
const mayWrite = computed(() => session.may('write_contacts'))
const actions = computed(() => [
  ...(mayWrite.value ? [details.value?.archived ? { value: 'unarchive', label: t('contacts.restore') } : { value: 'archive', label: t('contacts.archive') },
  details.value?.blocked ? { value: 'unblock', label: t('contacts.unblock') } : { value: 'block', label: t('contacts.block') }] : []),
  ...(mayWrite.value && details.value?.blocked && details.value.network ? [{ value: 'network', label: t('contacts.blockNetwork') }] : []),
  ...(session.may('export_contacts') ? [{ value: 'export', label: t('contacts.export') }] : []),
  ...(session.may('delete_contacts') ? [{ value: 'delete', label: t('action.delete') }] : []),
])
async function act(action: string) {
  if (action === 'block' || action === 'network') return void (blocking.value = action)
  if (action === 'export') return void (exporting.value = true)
  if (action === 'delete') return askDelete()
  const params = { path: { contact_id: props.id } }
  const reply = await (action === 'archive' ? api.POST('/contacts/{contact_id}/archive', { params })
    : action === 'unarchive' ? api.POST('/contacts/{contact_id}/unarchive', { params })
      : api.DELETE('/api/greetwell/1/contacts/{id}/block', { params: { path: { id: props.id } } })).catch(() => undefined)
  failed.value = !reply?.response.ok
  if (!failed.value) await again()
}
async function detach(id: string) {
  const reply = await api.DELETE('/contacts/{contact_id}/companies/{company_id}', { params: { path: { contact_id: props.id, company_id: id } } }).catch(() => undefined)
  failed.value = !reply?.response.ok
  if (!failed.value) await again()
}
const remove = () => api.DELETE('/contacts/{contact_id}', { params: { path: { contact_id: props.id } } })

// Only a lead merges into a user, whichever of them is open.
const merging = ref(false)
const other = ref<Schemas['ContactSummary']>()
const canMerge = (c: Schemas['ContactSummary']) => c.role !== contact.value?.role
const names = computed(() => {
  const [here, there] = [nameOf(contact.value ?? {}), nameOf(other.value ?? {})]
  return contact.value?.role === 'lead' ? { from: here, into: there } : { from: there, into: here }
})
const target = () => (contact.value?.role === 'lead' ? other.value!.id : props.id)
const merge = () => api.POST('/contacts/merge', { body: { from: contact.value?.role === 'lead' ? props.id : other.value!.id, into: target() } })
async function merged() {
  if (target() === props.id) await again()
  else emit('gone', target())
}

const text = ref('')
const problem = ref('')
const saving = ref(false)
watch(text, (typed) => {
  dirty.value = !!typed.trim()
  problem.value = ''
})
const others = usePresence(() => ({ kind: 'contact', id: props.id }), () => !!text.value.trim())
useUnsaved(() => !!text.value.trim())
async function addNote(event: Event) {
  if (saving.value) return
  if (!text.value.trim()) {
    problem.value = t('contacts.noteMissing')
    return focusError(event.target as HTMLElement)
  }
  saving.value = true
  const reply = await api.POST('/contacts/{contact_id}/notes', { params: { path: { contact_id: props.id } }, body: { body: noteHTML(text.value) } }).catch(() => undefined)
  saving.value = false
  failed.value = !reply?.data
  if (!reply?.data) return
  notes.value = [reply.data, ...notes.value]
  text.value = ''
}
</script>

<template>
  <LoadingSpinner v-if="state === 'loading'" />
  <EmptyState v-else-if="state === 'missing'" :title="t('contacts.missing')" :text="t('contacts.missingText')" />
  <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <div v-else-if="contact && details" class="grid gap-6">
    <div class="flex flex-wrap items-center gap-3">
      <PersonAvatar :name="nameOf(contact)" />
      <ContactMarks :role="contact.role" :archived="details.archived" :blocked="details.blocked" />
      <div class="ms-auto flex gap-1">
        <AppButton v-if="mayWrite" @click="editing = true">{{ t('action.edit') }}</AppButton>
        <ChoiceMenu v-if="actions.length" icon="more" :label="t('contacts.more')" :options="actions" @choose="act" />
      </div>
      <AppButton v-if="session.may('write_conversations') && settings.types.some(row => !row.archived)" @click="creatingTicket = true">{{ t('tickets.new') }}</AppButton>
      <TicketForm v-if="creatingTicket" v-model:open="creatingTicket" :contact="id" :settings="settings" @saved="created = $event; load()" />
      <RouterLink v-if="created" :to="{ path: '/inbox', query: { conversation: created } }" class="underline">{{ t('tickets.open') }}</RouterLink>
      <PresentPeople :people="others" />
      <div role="alert" class="w-full"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </div>

    <section v-if="details.duplicates.length" class="rounded border border-rule p-4">
      <h3 class="font-bold">{{ t('contacts.duplicates') }}</h3>
      <p class="text-muted">{{ t('contacts.duplicatesText') }}</p>
      <ul class="mt-2 divide-y divide-hair">
        <li v-for="c in details.duplicates" :key="c.id" class="flex flex-wrap items-center gap-3 py-2">
          <RouterLink :to="`/contacts?contact=${c.id}`" class="inline-block min-h-6 min-w-0 font-bold underline wrap-anywhere"><bdi>{{ nameOf(c) }}</bdi></RouterLink>
          <ContactMarks :role="c.role" :archived="c.archived" :blocked="c.blocked" />
          <AppButton v-if="mayWrite && canMerge(c)" class="ms-auto" @click="other = c; merging = true">{{ t('contacts.merge') }}</AppButton>
        </li>
      </ul>
    </section>

    <section>
      <h3 class="mb-2 font-bold">{{ t('contacts.details') }}</h3>
      <dl class="grid grid-cols-[repeat(auto-fit,minmax(min(100%,14rem),1fr))] gap-4">
        <div v-for="f in facts" :key="'key' in f ? f.key : f.label" class="min-w-0">
          <dt class="text-muted wrap-anywhere"><bdi>{{ f.label }}</bdi></dt>
          <dd class="wrap-anywhere"><a v-if="f.href" :href="f.href" class="inline-block min-h-6 underline"><bdi>{{ f.value }}</bdi></a><bdi v-else>{{ f.value }}</bdi></dd>
        </div>
      </dl>
    </section>

    <TagBar :tags="tags.map((x) => ({ id: x.id!, name: x.name! }))" :editable="mayWrite" :attach="attachTag" :detach="detachTag" @changed="again" />

    <section v-if="segments.length">
      <h3 class="mb-2 font-bold">{{ t('c2.segmentsTitle') }}</h3>
      <div class="flex flex-wrap gap-2">
        <span v-for="seg in segments" :key="seg.id" class="rounded bg-tag px-2 py-0.5 text-sm"><bdi>{{ seg.name }}</bdi></span>
      </div>
    </section>

    <section>
      <div class="mb-2 flex flex-wrap items-center gap-3"><h3 class="grow font-bold">{{ t('companies.title') }}</h3><AppButton v-if="mayWrite" @click="attaching = true">{{ t('contacts.addCompany') }}</AppButton></div>
      <p v-if="!companies.length" class="text-muted">{{ t('contacts.noCompanies') }}</p>
      <ul v-else class="divide-y divide-hair border-y border-hair">
        <li v-for="c in companies" :key="c.id" class="flex items-center gap-3 py-1">
          <RouterLink :to="`/companies?company=${c.id}`" class="inline-block min-h-6 min-w-0 grow underline wrap-anywhere"><bdi>{{ companyName(c) }}</bdi></RouterLink>
          <IconButton v-if="mayWrite" icon="close" :label="t('picker.remove', { name: companyName(c) })" @click="detach(c.id!)" />
        </li>
      </ul>
    </section>

    <section>
      <h3 class="mb-2 font-bold">{{ t('contacts.notes') }}</h3>
      <form v-if="mayWrite" novalidate @submit.prevent="addNote">
        <FormField :label="t('contacts.newNote')" :hint="t('contacts.notesHint')" :error="problem"><TextArea v-model="text" maxlength="10000" /></FormField>
        <AppButton type="submit" :aria-busy="saving">{{ saving ? t('state.loading') : t('contacts.addNote') }}</AppButton>
      </form>
      <ul v-if="notes.length" class="mt-4 divide-y divide-hair border-y border-hair">
        <li v-for="n in notes" :key="n.id" class="py-3">
          <p class="text-sm text-muted"><bdi>{{ n.author?.name ?? t('contacts.formerOwner') }}</bdi> · {{ showTime(n.created_at!) }}</p>
          <p dir="auto" class="whitespace-pre-wrap wrap-anywhere">{{ noteText(n.body!) }}</p>
        </li>
      </ul>
      <AppButton v-if="older" class="mt-4" @click="showOlder">{{ t('contacts.olderNotes') }}</AppButton>
    </section>

    <BlockDialog v-if="blocking && mayWrite" :id="id" :network-only="blocking === 'network'" @close="blocking = undefined" @done="again" />
    <ContactForm v-model:open="editing" :contact="contact" @saved="again" />
    <AttachDialog v-model:open="attaching" :contact="id" @saved="again" />
    <ConfirmDialog @keydown.esc.capture.prevent v-model:open="deleting" :title="t('contacts.deleteTitle')" :text="t('contacts.deleteText', { name: nameOf(contact) })" :action="t('action.delete')" :act="remove" @done="emit('gone')">
      <ul class="mt-4 list-disc ps-6">
        <li>{{ t('contacts.deleteAll', { count: goes.conversations }) }}</li>
        <li v-if="goes.keptTickets">{{ t('tickets.kept', { count: goes.keptTickets }) }}</li>
        <li v-if="goes.shared">{{ t('contacts.deleteShared', { count: goes.shared }) }}</li>
      </ul>
    </ConfirmDialog>
    <ExportDialog :private-tickets="details.privateTickets" :id="id" v-model:open="exporting" :name="nameOf(contact)" />
    <ConfirmDialog v-model:open="merging" :title="t('contacts.mergeTitle')" :text="t('contacts.mergeText', names)" :action="t('contacts.merge')" :act="merge" @done="merged" />
  </div>
</template>
