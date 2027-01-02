<script setup lang="ts">
import { computed, nextTick, reactive, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import CheckBox from '../ui/CheckBox.vue'
import FormActions from '../ui/FormActions.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'
import { useFieldLabel, useStateNames } from '../tickets/tickets'

type Field = Schemas['TicketField']
type State = Schemas['DeskTicketState']
const props = defineProps<{ type?: Schemas['DeskTicketType']; states: State[]; full: boolean }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const { team } = useStateNames()
const id = useId()
const row = props.type
const categories = computed(() => ['Customer', 'Back-office', 'Tracker'].map(value => ({ value, label: t(`tickets.${value}`) })))
const kinds = computed(() => [
  { value: 'string', label: t('c2.type.string') }, { value: 'list', label: t('c2.type.options') },
  { value: 'integer', label: t('c2.type.integer') }, { value: 'decimal', label: t('c2.type.float') },
  { value: 'boolean', label: t('c2.type.boolean') }, { value: 'datetime', label: t('tickets.time') },
])
const locked = ref(false)
const errors = ref<Record<string, string>>({})
const limit = () => t('tickets.limit', { active: 100, total: 1000 })
const active = (item: { archived: boolean }) => !item.archived
// Archiving an unsaved addition undoes it. Saved entries always keep their IDs.
const kept = (item: { id: string; archived: boolean }) => !!item.id || !item.archived
const first = props.states.filter((state, i, all) => all.findIndex(s => s.category === state.category) === i)
let key = 0
function field(f: Field) {
  return { ...f, key: ++key, items: f.items.map(item => ({ ...item, key: ++key })) }
}
const draft = reactive({
  name: row?.name ?? '', icon: row?.icon ?? '🎟️', description: row?.description ?? '',
  category: row?.category ?? 'Customer', archived: row?.archived ?? false,
  states: row?.states.filter(value => props.states.some(s => s.id === value)) ?? first.map(s => s.id),
  fields: row?.fields.map(field) ?? [],
})
const before = JSON.stringify(draft)
const selected = computed(() => draft.states.map(value => props.states.find(s => s.id === value)!))
const available = computed(() => props.states.filter(s => !draft.states.includes(s.id)))
// On creation the server supplies both fields before the ones we send.
const defaults = row ? 0 : 2
const full = computed(() => draft.fields.filter(active).length + defaults >= 100 || draft.fields.filter(kept).length + defaults >= 1000)
const fieldLabel = useFieldLabel()
const nameOf = (f: Field) => fieldLabel(f.name) || t('tickets.field')
async function focusNew(key: number) {
  await nextTick()
  document.getElementById(`${id}-${key}`)?.querySelector('input')?.focus()
}
function addField() {
  const next = field({ id: '', name: '', description: '', builtIn: false, required: false, kind: 'string', multiline: false, archived: false, items: [] })
  draft.fields.push(next)
  void focusNew(next.key)
}
function addItem(f: ReturnType<typeof field>) {
  f.items.push({ key: ++key, id: '', text: '', archived: false })
  void focusNew(key)
}
async function move<T>(list: T[], index: number, step: number, event: MouseEvent) {
  const button = event.currentTarget as HTMLButtonElement
  list.splice(index + step, 0, list.splice(index, 1)[0]!)
  await nextTick()
  // At either end the other direction is the only available move.
  const target = button.disabled ? button.parentElement?.querySelector('button:not(:disabled)') : button
  if (target instanceof HTMLElement) target.focus()
}

function save() {
  const problems: Record<string, string> = {}
  function check(key: string, text: string, max?: number) {
    const value = max ? text : text.trim()
    if (!value && !max) problems[key] = t('email.nameRequired')
    else if ([...value].length > (max ?? 255)) problems[key] = t('tickets.length', { count: max ?? 255 })
  }
  check('name', draft.name)
  check('description', draft.description, 2048)
  check('icon', draft.icon, 32)
  if (props.full && row?.archived && !draft.archived) problems.archived = limit()
  if (['submitted', 'in_progress', 'resolved'].some(category => !selected.value.some(s => s.category === category))) problems.states = t('tickets.requiredStates')
  if (draft.fields.filter(active).length + defaults > 100 || draft.fields.filter(kept).length + defaults > 1000) problems.fields = limit()
  const fields = draft.fields.filter(kept).map(f => {
    check('name' + f.key, f.name)
    check('description' + f.key, f.description, 2048)
    const seen = new Set<string>()
    const items = f.kind === 'list' ? f.items.filter(kept).map(item => {
      const text = item.text.trim()
      check('item' + item.key, text)
      if (!item.archived) {
        if (seen.has(text)) problems['item' + item.key] = t('tickets.duplicate')
        seen.add(text)
      }
      return { ...(item.id && { id: item.id }), text, archived: item.archived }
    }) : undefined
    if (seen.size > 100 || (items?.length ?? 0) > 1000) problems['items' + f.key] = limit()
    // The server keeps a list that is left out. All of them together can be too large to send.
    const old = row?.fields.find(one => one.id === f.id)?.items.map(({ id, text, archived }) => ({ id, text, archived }))
    const same = !!old && JSON.stringify(items) === JSON.stringify(old)
    return { ...(f.id && { id: f.id }), name: f.name, description: f.description, kind: f.kind,
      multiline: f.kind === 'string' && f.multiline, required: f.required, archived: f.archived, items: same ? undefined : items }
  })
  errors.value = problems
  if (Object.keys(problems).length) return
  const body = { ...draft, fields, states: [...draft.states] }
  const sent = row ? api.PUT('/api/greetwell/1/ticket-types/{id}', { params: { path: { id: row.id } }, body })
    : api.POST('/api/greetwell/1/ticket-types', { body })
  return sent.then(reply => {
    for (const key of Object.keys(reply.error?.error.fields ?? {})) {
      if (key === 'category' && row) {
        draft.category = row.category
        locked.value = true
        errors.value.category = t('tickets.fixed')
      } else if (key === 'types') errors.value[row ? 'archived' : 'name'] = limit()
      else if (key === 'states') errors.value.states = t('tickets.requiredStates')
      else if (key === 'items') {
        for (const f of draft.fields) if (f.kind === 'list') errors.value['items' + f.key] = t('tickets.checkItems')
      } else if (['fields', 'kind', 'name', 'description', 'icon', 'category'].includes(key)) {
        errors.value[key === 'kind' ? 'fields' : key] = t('tickets.check')
      }
    }
    return reply
  })
}
</script>

<template>
  <FormDialog v-model:open="open" large :title="row ? t('tickets.editType') : t('tickets.newType')" :dirty="JSON.stringify(draft) !== before" :save="save" :refused="() => !!Object.keys(errors).length" @saved="emit('saved')" @keydown.esc.capture.prevent>
    <FormRow>
      <FormField :label="t('contacts.name')" :hint="draft.category === 'Customer' ? t('tickets.visible') : undefined" :error="errors.name"><TextInput v-model="draft.name" dir="auto" /></FormField>
      <FormField :label="t('tickets.icon')" :error="errors.icon"><TextInput v-model="draft.icon" dir="auto" /></FormField>
    </FormRow>
    <FormField :label="t('c2.description')" :error="errors.description"><TextArea v-model="draft.description" /></FormField>
    <div tabindex="-1" :aria-invalid="locked && !!errors.category || undefined">
      <FormField :label="t('tickets.category')" :hint="t(`tickets.${draft.category}Hint`)" :error="errors.category">
        <SelectInput :model-value="draft.category" @update:model-value="draft.category = $event as typeof draft.category" :options="categories" :disabled="locked" />
      </FormField>
    </div>
    <fieldset class="mb-4 min-w-0" tabindex="-1" :aria-invalid="!!errors.states || undefined">
      <legend class="font-bold">{{ t('tickets.states') }}</legend>
      <p v-if="errors.states" role="alert" class="font-bold text-accent">{{ errors.states }}</p>
      <p v-else class="text-muted">{{ t('tickets.requiredStates') }}</p>
      <div v-for="(state, i) in [...selected, ...available]" :key="state.id" class="flex flex-wrap items-center gap-2 py-1">
        <label class="flex min-h-11 min-w-0 grow items-center gap-2 wrap-anywhere">
          <input v-model="draft.states" type="checkbox" class="size-5 shrink-0 accent-accent" :value="state.id" />
          <bdi>{{ team(state) }}</bdi><span v-if="state.name" class="text-muted">{{ t(`tickets.${state.category}`) }}</span>
        </label>
        <div v-if="i < selected.length" class="flex flex-wrap gap-2">
          <AppButton :disabled="i === 0" :aria-label="`${t('tickets.up')}: ${team(state)}`" @click="move(draft.states, i, -1, $event)">{{ t('tickets.up') }}</AppButton>
          <AppButton :disabled="i === selected.length - 1" :aria-label="`${t('tickets.down')}: ${team(state)}`" @click="move(draft.states, i, 1, $event)">{{ t('tickets.down') }}</AppButton>
        </div>
      </div>
    </fieldset>
    <section class="space-y-3 wrap-anywhere" tabindex="-1" :aria-invalid="!!errors.fields || undefined">
      <h3>{{ t('tickets.fields') }}</h3>
      <p v-if="errors.fields" role="alert" class="font-bold text-accent">{{ errors.fields }}</p>
      <p v-if="!row">{{ t('help.articleTitle') }} · {{ t('c2.description') }}</p>
      <fieldset v-for="(f, i) in draft.fields" :id="`${id}-${f.key}`" :key="f.key" class="min-w-0 rounded border border-rule p-3">
        <legend class="max-w-full font-bold"><bdi>{{ nameOf(f) }}</bdi></legend>
        <FormRow v-if="!f.builtIn">
          <FormField :label="t('contacts.name')" :error="errors['name' + f.key]"><TextInput v-model="f.name" dir="auto" /></FormField>
          <FormField :label="t('c2.typeLabel')">
            <SelectInput :model-value="f.kind" @update:model-value="f.kind = $event as Field['kind']" :options="kinds" :disabled="!!f.id" />
          </FormField>
        </FormRow>
        <FormField :label="t('c2.description')" :error="errors['description' + f.key]"><TextInput v-model="f.description" dir="auto" /></FormField>
        <CheckBox v-if="f.kind === 'string' && !f.builtIn" v-model="f.multiline" :label="t('tickets.multiline')" />
        <CheckBox v-model="f.required" :label="t('tickets.required')" />
        <div v-if="f.kind === 'list'" class="mb-3" tabindex="-1" :aria-invalid="!!errors['items' + f.key] || undefined">
          <FormRow v-for="item in f.items" :id="`${id}-${item.key}`" :key="item.key">
            <FormField :label="item.archived ? t('contacts.archived') : t('tickets.item')" :error="errors['item' + item.key]"><TextInput v-model="item.text" dir="auto" /></FormField>
            <FormActions><AppButton :aria-label="`${t(item.archived ? 'contacts.restore' : 'contacts.archive')}: ${item.text || t('tickets.item')}`" @click="item.archived = !item.archived">{{ t(item.archived ? 'contacts.restore' : 'contacts.archive') }}</AppButton></FormActions>
          </FormRow>
          <p v-if="errors['items' + f.key]" role="alert" class="font-bold text-accent">{{ errors['items' + f.key] }}</p>
          <p v-if="f.items.filter(active).length >= 100 || f.items.filter(kept).length >= 1000" class="text-muted">{{ limit() }}</p>
          <AppButton v-else @click="addItem(f)">{{ t('tickets.addItem') }}</AppButton>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <AppButton :disabled="i === 0" :aria-label="`${t('tickets.up')}: ${nameOf(f)}`" @click="move(draft.fields, i, -1, $event)">{{ t('tickets.up') }}</AppButton>
          <AppButton :disabled="i === draft.fields.length - 1" :aria-label="`${t('tickets.down')}: ${nameOf(f)}`" @click="move(draft.fields, i, 1, $event)">{{ t('tickets.down') }}</AppButton>
          <span v-if="f.archived">{{ t('contacts.archived') }}</span>
          <AppButton v-if="!f.builtIn" :aria-label="`${t(f.archived ? 'contacts.restore' : 'contacts.archive')}: ${nameOf(f)}`" @click="f.archived = !f.archived">{{ t(f.archived ? 'contacts.restore' : 'contacts.archive') }}</AppButton>
        </div>
      </fieldset>
      <p v-if="full" class="text-muted">{{ limit() }}</p>
      <AppButton v-else @click="addField">{{ t('tickets.addField') }}</AppButton>
    </section>
    <div v-if="row" tabindex="-1" :aria-invalid="!!errors.archived || undefined">
      <CheckBox v-model="draft.archived" :label="t('contacts.archived')" />
      <p v-if="errors.archived" role="alert" class="font-bold text-accent">{{ errors.archived }}</p>
    </div>
  </FormDialog>
</template>
