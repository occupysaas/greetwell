<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import CheckBox from '../ui/CheckBox.vue'
import FormActions from '../ui/FormActions.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import SearchInput from '../ui/SearchInput.vue'
import TextInput from '../ui/TextInput.vue'
import { readLength, showLength, targets, toHours, toSpans, usual, wrongSpan, zones, type Times } from './times'

// Changes the office hours and targets of `team`, or of the standard. `times` is what it has
// now, and `from` what a new one starts with.
const props = defineProps<{ team: string; name: string; times: Times | null; from: Times | null }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t, locale } = useI18n()

let next = 0
const values = reactive({
  zone: '', always: false,
  spans: [] as (ReturnType<typeof toSpans>[number] & { key: number })[],
  holidays: [] as (Times['holidays'][number] & { key: number })[],
  lengths: { firstReply: '', nextReply: '', closing: '' },
})
let before = ''
const problems = ref<Record<string, string>>({})
const at = ref('')
const localText = (d: Date) => new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
watch(open, (shown) => {
  if (!shown) return
  const now = props.times ?? props.from ?? usual()
  Object.assign(values, {
    zone: now.zone, always: !now.hours.length,
    spans: toSpans(now.hours.length ? now.hours : usual().hours).map((s) => ({ ...s, key: next++ })),
    holidays: now.holidays.map((h) => ({ ...h, key: next++ })),
    lengths: { firstReply: showLength(now.firstReply), nextReply: showLength(now.nextReply), closing: showLength(now.closing) },
  })
  before = JSON.stringify(values)
  problems.value = {}
  // Late on a Friday shows best what office hours do.
  const friday = new Date()
  friday.setDate(friday.getDate() + ((12 - friday.getDay()) % 7 || 7))
  friday.setHours(16, 0)
  at.value = localText(friday)
}, { immediate: true })
const dirty = computed(() => JSON.stringify(values) !== before)
const zoneOptions = computed(() => zones(values.zone))

/** The days, in the order of the language. */
const days = computed(() => {
  const info = new Intl.Locale(locale.value) as Intl.Locale & { getWeekInfo?: () => { firstDay: number } }
  const first = (info.getWeekInfo?.().firstDay ?? 1) % 7
  const name = new Intl.DateTimeFormat(locale.value, { weekday: 'long', timeZone: 'UTC' })
  // 4 January 2026 is a Sunday.
  return Array.from({ length: 7 }, (_, i) => (first + i) % 7).map((day) => ({ day, name: name.format(Date.UTC(2026, 0, 4 + day)) }))
})
const addSpan = () => values.spans.push({ key: next++, days: Array(7).fill(false), from: '09:00', to: '17:00' })
const addHoliday = () => values.holidays.push({ key: next++, date: '', name: '', annual: false })

function wrong() {
  const found: Record<string, string> = {}
  if (!values.always) for (const s of values.spans) {
    if (!s.days.includes(true)) found[`days-${s.key}`] = t('times.daysMissing')
    if (wrongSpan(s)) found[`to-${s.key}`] = t('times.hoursWrong')
  }
  const seen = new Set<string>()
  for (const h of values.holidays) {
    const day = h.annual ? h.date.slice(5) : h.date
    if (!h.date || seen.has(day)) found[`date-${h.key}`] = t('times.dateWrong')
    seen.add(day)
  }
  for (const [field] of targets) if (readLength(values.lengths[field]) === undefined) found[field] = t('times.targetWrong')
  return found
}
const body = (): Times => ({
  zone: values.zone || 'UTC', hours: values.always ? [] : toHours(values.spans),
  holidays: values.holidays.map(({ date, name, annual }) => ({ date, name, annual })),
  firstReply: readLength(values.lengths.firstReply) ?? null, nextReply: readLength(values.lengths.nextReply) ?? null, closing: readLength(values.lengths.closing) ?? null,
})
function save() {
  problems.value = wrong()
  if (Object.keys(problems.value).length) return
  return api.PUT('/api/greetwell/1/response-times/{team}', { params: { path: { team: props.team } }, body: body() })
}
function refused(status: number) {
  if (status === 400) problems.value.closing = t('times.unreachable')
  return status === 400
}

const due = ref<{ target: string; time: string }[]>()
watch([() => JSON.stringify(values), at, open, locale], (_new, _old, cleanup) => {
  if (!open.value || !at.value || Object.keys(wrong()).length) {
    due.value = undefined
    return
  }
  const controller = new AbortController()
  const timer = setTimeout(async () => {
    const sent = body()
    const { data } = await api.POST('/api/greetwell/1/response-times/example', { body: { ...sent, at: at.value.slice(0, 16) }, signal: controller.signal }).catch(() => ({ data: undefined }))
    if (controller.signal.aborted) return
    const show = new Intl.DateTimeFormat(locale.value, { weekday: 'long', day: 'numeric', month: 'long', hour: 'numeric', minute: '2-digit', timeZone: sent.zone })
    due.value = data && targets.flatMap(([field, kind]) => (data[field] === null ? [] : [{ target: t(`clock.${kind}`), time: show.format(data[field]! * 1000) }]))
  }, 300)
  cleanup(() => { clearTimeout(timer); controller.abort() })
}, { immediate: true })
</script>

<template>
  <FormDialog v-model:open="open" large :title="t('times.edit', { name })" :dirty="dirty" :save="save" :refused="refused" @saved="emit('saved')">
    <p class="mb-4 max-w-prose text-muted">{{ t('times.keep') }}</p>
    <h3 class="mb-2 text-lg font-bold">{{ t('times.targets') }}</h3>
    <p class="mb-2 max-w-prose text-muted">{{ t('times.targetHint') }}</p>
    <FormRow>
      <FormField v-for="[field, kind] in targets" :key="field" :label="t('times.target', { target: t(`clock.${kind}`) })" :error="problems[field]"><TextInput v-model="values.lengths[field]" autocomplete="off" maxlength="7" dir="ltr" /></FormField>
    </FormRow>

    <h3 class="mt-4 mb-2 text-lg font-bold">{{ t('times.hours') }}</h3>
    <div class="max-w-md"><FormField :label="t('times.zone')"><SearchInput v-model="values.zone" :options="zoneOptions" /></FormField></div>
    <CheckBox v-model="values.always" :label="t('times.always')" :hint="t('times.alwaysHint')" />
    <template v-if="!values.always">
      <fieldset v-for="(s, index) in values.spans" :key="s.key" class="mt-2 border-t border-hair pt-2" :aria-describedby="problems[`days-${s.key}`] ? `days-${s.key}` : undefined">
        <legend class="sr-only">{{ t('times.hours') }} {{ index + 1 }}</legend>
        <div class="grid grid-cols-[repeat(auto-fit,minmax(9rem,1fr))] gap-x-4" role="group" :aria-label="t('times.days')">
          <CheckBox v-for="d in days" :key="d.day" v-model="s.days[d.day]!" :label="d.name" />
        </div>
        <div role="alert"><p v-if="problems[`days-${s.key}`]" :id="`days-${s.key}`" class="text-sm font-bold text-accent">{{ problems[`days-${s.key}`] }}</p></div>
        <FormRow class="mt-2">
          <FormField :label="t('times.from')"><TextInput v-model="s.from" type="time" /></FormField>
          <FormField :label="t('times.to')" :hint="t('times.toHint')" :error="problems[`to-${s.key}`]"><TextInput v-model="s.to" type="time" /></FormField>
          <FormActions><AppButton v-if="values.spans.length > 1" :aria-label="`${t('times.remove')}: ${t('times.hours')} ${index + 1}`" @click="values.spans.splice(index, 1)">{{ t('times.remove') }}</AppButton></FormActions>
        </FormRow>
      </fieldset>
      <AppButton @click="addSpan">{{ t('times.addHours') }}</AppButton>
    </template>

    <h3 class="mt-6 mb-2 text-lg font-bold">{{ t('times.holidays') }}</h3>
    <fieldset v-for="(h, index) in values.holidays" :key="h.key">
      <legend class="sr-only">{{ t('times.holidays') }} {{ index + 1 }}</legend>
      <FormRow>
        <FormField :label="t('times.date')" :error="problems[`date-${h.key}`]"><TextInput v-model="h.date" type="date" min="2000-01-01" max="2200-12-31" /></FormField>
        <FormField :label="t('contacts.name')"><TextInput v-model="h.name" autocomplete="off" maxlength="100" dir="auto" /></FormField>
        <FormActions>
          <CheckBox v-model="h.annual" :label="t('times.annual')" />
          <AppButton :aria-label="`${t('times.remove')}: ${h.name || h.date || `${t('times.holidays')} ${index + 1}`}`" @click="values.holidays.splice(index, 1)">{{ t('times.remove') }}</AppButton>
        </FormActions>
      </FormRow>
    </fieldset>
    <AppButton :disabled="values.holidays.length >= 500" @click="addHoliday">{{ t('times.addHoliday') }}</AppButton>

    <div class="mt-6 max-w-md"><FormField :label="t('times.example')" :hint="t('times.exampleHint')"><TextInput v-model="at" type="datetime-local" min="2000-01-01T00:00" max="2200-12-31T23:59" /></FormField></div>
    <div aria-live="polite" data-example>
      <p v-for="d in due" :key="d.target">{{ t('times.exampleDue', d) }}</p>
      <p v-if="due && !due.length" class="text-muted">{{ t('times.exampleNone') }}</p>
    </div>
  </FormDialog>
</template>
