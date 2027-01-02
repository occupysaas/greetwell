<script setup lang="ts">
import { computed, nextTick, ref, useId, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { companyName, nameOf } from '../contacts/text'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import type { Choice } from '../ui/search'
import LinkDialog from './LinkDialog.vue'
import TicketForm from './TicketForm.vue'
import { internal, stored, useReload, useTicketText, type Ticket } from './tickets'

const props = defineProps<{ item: Schemas['InboxItem']; ticket?: Ticket; states: Choice[] }>()
const emit = defineEmits<{ refresh: [] }>()
const { t } = useI18n()
const session = useSessionStore()
const write = computed(() => session.may('write_conversations'))
const { settings, type, summary, label, value, state } = useTicketText()
const inside = computed(() => internal(props.item.ticket))
const kind = computed(() => type(props.ticket?.type ?? ''))
const states = computed(() => {
  const current = props.ticket?.state
  if (!current || props.states.some(o => o.value === current)) return props.states
  // A type may have stopped using the state that this ticket still has.
  return [{ value: current, label: state(current), disabled: true }, ...props.states]
})
const active = computed(() => settings.value.types.filter(row => !row.archived))
const customer = computed(() => active.value.some(row => row.category === 'Customer'))
const privateType = computed(() => active.value.some(row => row.category !== 'Customer'))
const contacts = computed(() => props.item.contacts.map(c => ({ value: c.id, label: nameOf(c) })))
const companies = ref<Choice[]>([])
watch(() => props.ticket?.company, async id => {
  companies.value = []
  if (!id || !session.may('see_contacts')) return
  const { data } = await api.GET('/companies/{company_id}', { params: { path: { company_id: id } } }).catch(() => ({ data: undefined }))
  if (data && props.ticket?.company === id) companies.value = [{ value: id, label: companyName(data) }]
}, { immediate: true })
const edit = ref(false)
const make = ref(false)
const create = ref(false)
const link = ref(false)
const links = computed(() => props.ticket?.links ?? props.item.links ?? [])
const linked = useId()
const linkName = (row: Ticket['links'][number]) => row.ticket ? summary(row.ticket) : row.title || '#' + row.id
const heading = useTemplateRef<HTMLElement>('heading')
const convert = useTemplateRef<InstanceType<typeof AppButton>>('convert')
watch(() => props.item.ticket, (ticket, previous) => {
  if (ticket && !previous && document.activeElement === convert.value?.$el) {
    // Conversion removes the button that had focus.
    void nextTick(() => heading.value?.focus())
  }
})
const busy = ref(false)
const redefine = useReload()
const problem = ref('')
async function change(body: { state: string } | { other: string }) {
  if (busy.value) return
  busy.value = true
  const id = props.item.id
  const result = await ('other' in body
    ? api.DELETE('/api/greetwell/1/inbox/{id}/links/{other}', { params: { path: { id, other: body.other } } })
    : api.PUT('/api/greetwell/1/inbox/{id}/ticket', { params: { path: { id } }, body })).catch(() => undefined)
  busy.value = false
  problem.value = result?.response.ok ? '' : t(result?.response.status === 409 ? 'tickets.conflict' : 'error.connection')
  if (result?.response.status === 400) void redefine()
  emit('refresh')
}
</script>

<template>
  <section v-if="item.ticket || links.length || write && (customer || privateType)" class="grid min-w-0 gap-2 wrap-anywhere">
    <h3 v-if="item.ticket" ref="heading" tabindex="-1" class="font-bold"><bdi>{{ summary(item.ticket) }}</bdi></h3>
    <template v-if="ticket && kind">
      <FormField v-if="write" :label="t('inbox.state')" class="max-w-sm">
        <SelectInput :model-value="ticket.state" :disabled="busy" @update:model-value="change({ state: $event })"
          :options="states" />
      </FormField>
      <dl class="grid min-w-0 gap-2 sm:grid-cols-2">
        <div v-for="f in kind.fields.filter(f => !f.archived || Object.hasOwn(ticket!.fields, f.name))" :key="f.id">
          <dt class="text-muted"><bdi>{{ label(f.name) }}</bdi></dt>
          <dd class="whitespace-pre-wrap"><bdi>{{ value(f, stored(ticket, f)) }}</bdi></dd>
        </div>
        <div v-if="session.may('see_contacts')">
          <dt class="text-muted">{{ t('contacts.company') }}</dt>
          <dd><bdi>{{ companies[0]?.label || '—' }}</bdi></dd>
        </div>
      </dl>
    </template>
    <template v-if="links.length">
      <component :is="item.ticket ? 'h4' : 'h3'" :id="linked" class="font-bold">{{ t('tickets.linked') }}</component>
      <ul :aria-labelledby="linked">
        <li v-for="row in links" :key="row.id" class="flex flex-wrap items-center gap-2">
          <RouterLink :to="{ path: '/inbox', query: { conversation: row.id } }" class="min-h-6 min-w-0 underline"><bdi>{{ linkName(row) }}</bdi></RouterLink>
          <AppButton v-if="write" :disabled="busy" :aria-label="t('tickets.unlinkName', { name: linkName(row) })" @click="change({ other: row.id })">{{ t('tickets.unlink') }}</AppButton>
        </li>
      </ul>
    </template>
    <div v-if="write" class="flex flex-wrap items-center gap-2">
      <AppButton v-if="!item.ticket && customer" ref="convert" @click="make = true">{{ t('tickets.make') }}</AppButton>
      <AppButton v-if="!inside && privateType && contacts.length" @click="create = true">{{ t('tickets.newInternal') }}</AppButton>
      <AppButton v-if="ticket && kind" @click="edit = true">{{ t('action.edit') }}</AppButton>
      <AppButton v-if="inside || privateType || links.length" @click="link = true">{{ t('tickets.link') }}</AppButton>
      <p v-if="problem" role="alert" class="text-accent">{{ problem }}</p>
      <TicketForm v-if="edit" v-model:open="edit" :id="item.id" :settings="settings" :ticket="ticket" :companies="session.may('see_contacts') ? companies : undefined" @saved="emit('refresh')" />
      <TicketForm v-if="make" v-model:open="make" :id="item.id" :settings="settings" :converted="!!item.ticket" @saved="emit('refresh')" />
      <TicketForm v-if="create" v-model:open="create" :settings="settings" :link="item.id" :contacts="contacts" :contact="contacts.length === 1 ? contacts[0]?.value : undefined" @saved="emit('refresh')" />
      <LinkDialog v-if="link" v-model:open="link" :id="item.id" :inside="inside" :links="links" @saved="emit('refresh')" />
    </div>
  </section>
</template>
