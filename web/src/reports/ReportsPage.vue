<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, type Schemas } from '../api/client'
import { showTime } from '../contacts/text'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import SelectInput from '../ui/SelectInput.vue'
import SeriesChart from '../ui/SeriesChart.vue'
import TextInput from '../ui/TextInput.vue'
import HowCounted from './HowCounted.vue'
import ReportList, { type Number as Behind } from './ReportList.vue'
import ReportNumber from './ReportNumber.vue'
import WorkTable from './WorkTable.vue'
import { makesSense, readAsked, showDay, showLength, spans, toWeeks, writeAsked, type Asked } from './period'

type Times = Schemas['ReportTimes'] | null
type Target = Schemas['ReportTarget'] | null
const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()

const asked = computed(() => readAsked(route.query))
const change = (to: Partial<Asked>) => void router.replace({ query: writeAsked({ ...asked.value, ...to }) })
const days = computed({ get: () => asked.value.days, set: (days) => change({ days }) })
const from = computed({ get: () => asked.value.from, set: (from) => change({ from }) })
const to = computed({ get: () => asked.value.to, set: (to) => change({ to }) })
const team = computed({ get: () => asked.value.team, set: (team) => change({ team }) })
const periods = computed(() => [...spans.map((value) => ({ value: value as string, label: t('reports.last', { count: value }) })), { value: '', label: t('reports.own') }])
const teams = shallowRef<{ value: string; label: string }[]>([])
void api.GET('/teams').then(({ data }) => (teams.value = (data?.teams ?? []).map((one) => ({ value: one.id!, label: one.name! })))).catch(() => {})
const teamChoices = computed(() => [{ value: 'any', label: t('reports.anyTeam') }, { value: 'none', label: t('reports.noTeam') }, ...teams.value])

const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
const valid = computed(() => makesSense(asked.value))
const question = computed(() => ({ from: asked.value.from, to: asked.value.to, team: asked.value.team, timeZone }))
const report = shallowRef<Schemas['Report']>()
const state = ref<'loading' | 'failed' | 'done'>('loading')
let latest = 0
async function load() {
  const mine = ++latest
  if (!valid.value) return
  state.value = 'loading'
  const { data } = await api.GET('/api/greetwell/1/reports', { params: { query: question.value } }).catch(() => ({ data: undefined }))
  if (mine !== latest) return
  report.value = data
  state.value = data ? 'done' : 'failed'
}
watch(() => JSON.stringify(question.value), load, { immediate: true })

const number = (n: number) => new Intl.NumberFormat(locale.value).format(n)
/** A time, with the full one beside it if they differ in kind. */
const length = (times: Times, which: 'median' | 'ninety') => (times ? showLength(times[which], report.value!.officeHours) : '–')
const inAll = (times: Times, which: 'medianAll' | 'ninetyAll') => (times && report.value!.officeHours ? `${t('reports.inOffice')} · ${t('reports.inAll', { time: showLength(times[which]) })}` : undefined)
const kept = (target: Target) => (target ? t('reports.of', { part: number(target.met), all: number(target.met + target.missed) }) : '–')

const weekly = computed(() => (report.value?.days.length ?? 0) > 60)
const chart = computed(() => {
  const all = weekly.value ? toWeeks(report.value!.days) : report.value!.days
  return {
    labels: all.map((d) => ({ short: showDay(d.day, 'short'), long: showDay(d.day, 'long') })),
    series: [
      { name: t('reports.new'), values: all.map((d) => d.fromCustomers + d.fromTeam), look: 'main' as const },
      { name: t('reports.closed'), values: all.map((d) => d.closed), look: 'done' as const },
    ],
  }
})

const names = computed<Record<Behind, string>>(() => ({
  open: t('reports.open'), snoozed: t('reports.snoozed'), waiting: t('reports.waiting'), fromCustomers: t('reports.fromCustomers'), fromTeam: t('reports.fromTeam'),
  closed: t('reports.closed'), reopened: t('reports.reopened'), noReply: t('reports.noReply'), closedNoReply: t('reports.closedNoReply'),
}))
/** The list that is open. It is in the address, so that "back" from a conversation shows it again. */
const shown = computed(() => (Object.keys(names.value) as Behind[]).find((key) => key === route.query.list))
const show = (list: Behind) => void router.push({ query: { ...writeAsked(asked.value), list } })
function hide() {
  const to = { query: writeAsked(asked.value) }
  // Otherwise the page would be in the history twice, and "back" would seem to do nothing.
  if (history.state?.back === router.resolve(to).fullPath) router.back()
  else void router.replace(to)
}
const listOpen = computed({ get: () => !!shown.value && valid.value, set: (open) => open || hide() })
const file = (kind: 'days' | 'each') => `/api/greetwell/1/reports/export?${new URLSearchParams({ kind, ...question.value, language: locale.value })}`
const grid = 'grid grid-cols-[repeat(auto-fill,minmax(min(100%,13rem),1fr))] gap-3'
</script>

<template>
  <PageHeader :title="t('nav.reports')" />
  <FormRow>
    <FormField :label="t('reports.period')"><SelectInput v-model="days" :options="periods" /></FormField>
    <template v-if="!days">
      <FormField :label="t('log.from')" :error="valid ? undefined : t('reports.wrongDays')"><TextInput v-model="from" type="date" min="1970-01-01" max="2200-12-31" /></FormField>
      <FormField :label="t('log.to')"><TextInput v-model="to" type="date" min="1970-01-01" max="2200-12-31" /></FormField>
    </template>
    <FormField :label="t('reports.team')"><SelectInput v-model="team" :options="teamChoices" /></FormField>
  </FormRow>
  <template v-if="valid">
    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'failed' || !report" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <div v-else class="grid grid-cols-1 gap-10" data-report>
      <div class="text-sm text-muted">
        <p v-if="!report.all" class="font-bold text-ink">{{ t('reports.partly') }}</p>
        <p>{{ t('reports.zone', { zone: timeZone.replaceAll('_', ' '), from: showTime(report.before.from), to: showTime(report.before.to) }) }}</p>
        <p>{{ t('reports.kept') }}</p>
      </div>
      <section aria-labelledby="now">
        <h2 id="now" class="mb-3 text-lg">{{ t('reports.now') }}</h2>
        <dl :class="grid">
          <ReportNumber v-for="key in (['open', 'snoozed', 'waiting'] as const)" :key="key" :label="names[key]" :value="number(report.now[key])" leads @show="show(key)" />
        </dl>
        <HowCounted :text="t('reports.howNow')" :about="t('reports.now')" />
      </section>
      <section aria-labelledby="volume">
        <h2 id="volume" class="mb-3 text-lg">{{ t('reports.volume') }}</h2>
        <dl :class="grid">
          <ReportNumber v-for="key in (['fromCustomers', 'fromTeam', 'closed', 'reopened'] as const)" :key="key" :label="names[key]" :value="number(report.numbers[key])" :before="number(report.earlier[key])" leads @show="show(key)" />
        </dl>
        <SeriesChart class="mt-6" :title="t('reports.chart')" :axis="t(weekly ? 'reports.week' : 'reports.day')" :labels="chart.labels" :series="chart.series" />
        <HowCounted :text="t('reports.howVolume')" :about="t('reports.volume')" />
      </section>
      <section aria-labelledby="first-reply">
        <h2 id="first-reply" class="mb-3 text-lg">{{ t('reports.firstReply') }}</h2>
        <p v-if="!report.numbers.firstReply" class="mb-3">{{ t('reports.noTimes') }}</p>
        <dl :class="grid">
          <ReportNumber :label="t('reports.median')" :value="length(report.numbers.firstReply, 'median')" :note="inAll(report.numbers.firstReply, 'medianAll')" :before="length(report.earlier.firstReply, 'median')" />
          <ReportNumber :label="t('reports.ninety')" :value="length(report.numbers.firstReply, 'ninety')" :note="inAll(report.numbers.firstReply, 'ninetyAll')" :before="length(report.earlier.firstReply, 'ninety')" />
          <ReportNumber v-for="key in (['noReply', 'closedNoReply'] as const)" :key="key" :label="names[key]" :value="number(report.numbers[key])" :before="number(report.earlier[key])" leads @show="show(key)" />
          <ReportNumber v-if="report.numbers.targets.firstReply" :label="t('reports.firstInTime')" :value="kept(report.numbers.targets.firstReply)" :before="kept(report.earlier.targets.firstReply)" />
          <ReportNumber v-if="report.numbers.targets.nextReply" :label="t('reports.nextInTime')" :value="kept(report.numbers.targets.nextReply)" :before="kept(report.earlier.targets.nextReply)" />
        </dl>
        <HowCounted :text="t('reports.howFirstReply')" :about="t('reports.firstReply')" />
      </section>
      <section aria-labelledby="closing">
        <h2 id="closing" class="mb-3 text-lg">{{ t('reports.closing') }}</h2>
        <p v-if="!report.numbers.closing" class="mb-3">{{ t('reports.noTimes') }}</p>
        <dl :class="grid">
          <ReportNumber :label="t('reports.medianClosing')" :value="length(report.numbers.closing, 'median')" :note="inAll(report.numbers.closing, 'medianAll')" :before="length(report.earlier.closing, 'median')" />
          <ReportNumber :label="t('reports.ninetyClosing')" :value="length(report.numbers.closing, 'ninety')" :note="inAll(report.numbers.closing, 'ninetyAll')" :before="length(report.earlier.closing, 'ninety')" />
          <ReportNumber v-if="report.numbers.targets.closing" :label="t('reports.closedInTime')" :value="kept(report.numbers.targets.closing)" :before="kept(report.earlier.targets.closing)" />
        </dl>
        <HowCounted :text="t('reports.howClosing')" :about="t('reports.closing')" />
      </section>
      <section aria-labelledby="workload">
        <h2 id="workload" class="mb-3 text-lg">{{ t('reports.workload') }}</h2>
        <h3 class="mb-1 font-bold">{{ t('reports.teammates') }}</h3>
        <p v-if="!report.everyone" class="mb-2 text-muted">{{ t('reports.ownRow') }}</p>
        <WorkTable :rows="report.people" :title="t('reports.teammates')" :nobody="t('reports.gone')" />
        <h3 class="mt-6 mb-1 font-bold">{{ t('reports.teams') }}</h3>
        <WorkTable :rows="report.teams" :title="t('reports.teams')" :nobody="t('reports.noTeam')" />
        <HowCounted :text="t('reports.howWorkload')" :about="t('reports.workload')" />
      </section>
      <section aria-labelledby="export">
        <h2 id="export" class="mb-3 text-lg">{{ t('reports.export') }}</h2>
        <p class="mb-3 max-w-prose">{{ t('reports.exportText') }}</p>
        <div class="flex flex-wrap gap-3">
          <AppButton :href="file('days')" download>{{ t('reports.exportDays') }}</AppButton>
          <AppButton :href="file('each')" download>{{ t('reports.exportEach') }}</AppButton>
        </div>
      </section>
    </div>
  </template>
  <AppDialog v-model:open="listOpen" wide :title="shown ? names[shown] : ''">
    <ReportList v-if="shown" :key="shown" :query="{ ...question, number: shown }" />
  </AppDialog>
</template>
