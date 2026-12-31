<script lang="ts">
/** `values` has one entry for each label. Exact decimals can be text, and undefined leaves a gap.
 * `look` tells the series apart without their colors. */
export type Series = { name: string; values: (number | string | undefined)[]; look: 'main' | 'middle' | 'done' | 'guide' }
</script>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from './AppButton.vue'
import { scale } from './scale'

// Lines or bars over some labels, such as days, and the same data as a table.
// `short` goes below the chart and `long` into the table, whose first column is `axis`.
// The drawing runs from left to right in every language, like numbers do.
const { title, axis, labels, series, bars = false } = defineProps<{ title: string; axis: string; labels: { short: string; long: string }[]; series: Series[]; bars?: boolean }>()
const { t, locale } = useI18n()

const box = useTemplateRef<HTMLElement>('box')
const width = ref(0)
const size = new ResizeObserver(([entry]) => (width.value = Math.floor(entry!.contentRect.width)))
onMounted(() => size.observe(box.value!))
onBeforeUnmount(() => size.disconnect())

const exact = computed(() => new Intl.NumberFormat(locale.value, { maximumSignificantDigits: 21 }))
// Intl takes exact decimals as text, though the ES2023 types omit them.
const show = (value: number | string | undefined) => value === undefined ? '–' : exact.value.format(value as number)
const numbers = computed(() => series.map((s) => s.values.map((v) => v === undefined ? undefined : Number(v))))

const height = 260, top = 12, bottom = height - 28
const ticks = computed(() => scale(numbers.value.flat().filter((v) => v !== undefined)))
const tickLabels = computed(() => {
  const format = new Intl.NumberFormat(locale.value, { maximumSignificantDigits: 6, notation: Math.max(...ticks.value.map(Math.abs)) < 10000 ? 'standard' : 'compact' })
  return ticks.value.map((v) => format.format(v))
})
const start = computed(() => Math.max(...tickLabels.value.map((text) => text.length)) * 8 + 10)
const band = computed(() => Math.max(0, width.value - start.value) / Math.max(1, labels.length))
const x = (n: number) => start.value + (n + 0.5) * band.value
const y = (value: number) => {
  const low = ticks.value[0]!, high = ticks.value.at(-1)!
  return bottom - (value - low) / (high - low) * (bottom - top)
}
/** Every so many labels fit below the chart. */
const every = computed(() => Math.max(1, Math.ceil((Math.max(...labels.map((l) => l.short.length)) * 7 + 12) / (band.value || 1))))
const path = (values: (number | undefined)[]) =>
  values.map((v, n) => v === undefined ? '' : `${n && values[n - 1] !== undefined ? 'L' : 'M'}${x(n)} ${y(v)}`).join('')
const bar = computed(() => Math.min(28, band.value * 0.8 / Math.max(1, series.length)))
/** Every so many points have a marker. On a long chart only some do, but never none, because they tell the lines apart. */
const markers = computed(() => band.value >= 9 ? 1 : Math.ceil(24 / (band.value || 1)))

const colors = { main: 'text-ink', middle: 'text-muted', done: 'text-selected-rule', guide: 'text-muted' }
const strokes = { main: 3, middle: 3, done: 2, guide: 2 }
const dashes: Record<string, string> = { middle: '2 4', guide: '6 4' }

const at = ref<number>()
function point(event: PointerEvent) {
  const n = Math.floor((event.clientX - box.value!.getBoundingClientRect().left - start.value) / band.value)
  at.value = n >= 0 && n < labels.length ? n : undefined
}
/** After a tap the numbers stay. */
const leave = (event: PointerEvent) => event.pointerType === 'mouse' && (at.value = undefined)

const table = ref(false)
const tableLabel = computed(() => t(table.value ? 'chart.hideTable' : 'chart.showTable'))
</script>

<template>
  <figure class="min-w-0">
    <ul class="mb-2 flex flex-wrap gap-x-5 gap-y-1">
      <li v-for="s in series" :key="s.name" class="flex min-w-0 items-center gap-2">
        <svg aria-hidden="true" width="32" height="14" class="shrink-0" :class="colors[s.look]">
          <rect v-if="bars" x="9" y="1" width="13" height="12" stroke="currentColor" stroke-width="2" :fill="s.look === 'main' ? 'currentColor' : 'none'" />
          <template v-else>
            <line x1="0" x2="32" y1="7" y2="7" stroke="currentColor" :stroke-width="strokes[s.look]" :stroke-dasharray="dashes[s.look]" />
            <path v-if="s.look === 'middle'" d="M16 1l6 6-6 6-6-6z" fill="currentColor" />
            <circle v-else-if="s.look === 'main'" cx="16" cy="7" r="4" fill="currentColor" />
            <rect v-else-if="s.look === 'done'" x="12" y="3" width="8" height="8" fill="currentColor" />
          </template>
        </svg>
        <span class="min-w-0 wrap-anywhere">{{ s.name }}</span>
      </li>
    </ul>
    <div ref="box" dir="ltr" class="relative" :style="{ height: `${height}px` }" @pointermove="point" @pointerdown="point" @pointerleave="leave">
      <svg v-if="width" role="img" :aria-label="title" :width="width" :height="height" class="block text-sm">
        <g class="text-hair">
          <line v-for="tick in ticks" :key="tick" :x1="start" :x2="width" :y1="y(tick)" :y2="y(tick)" stroke="currentColor" />
        </g>
        <line class="text-rule" :x1="start" :x2="width" :y1="y(0)" :y2="y(0)" stroke="currentColor" />
        <line v-if="at !== undefined && !bars" class="text-muted" :x1="x(at)" :x2="x(at)" :y1="top" :y2="bottom" stroke="currentColor" />
        <g class="text-muted" fill="currentColor">
          <text v-for="(tick, n) in ticks" :key="tick" :x="start - 6" :y="y(tick) + 4" text-anchor="end">{{ tickLabels[n] }}</text>
          <template v-for="(label, n) in labels" :key="n">
            <text v-if="n % every === 0" :x="Math.min(Math.max(x(n), label.short.length * 3.5), width - label.short.length * 3.5)" :y="height - 8" text-anchor="middle" :style="{ direction: locale === 'he' ? 'rtl' : 'ltr' }">{{ label.short }}</text>
          </template>
        </g>
        <g v-for="(s, i) in series" :key="s.name" :class="colors[s.look]">
          <template v-if="bars">
            <template v-for="(v, n) in numbers[i]" :key="n">
              <rect v-if="v" :x="x(n) + (i - series.length / 2) * bar + 2" :y="Math.min(y(v), y(0))" :width="Math.max(1, bar - 4)" :height="Math.abs(y(v) - y(0))"
                stroke="currentColor" stroke-width="2" :fill="s.look === 'main' ? 'currentColor' : 'none'" />
            </template>
          </template>
          <template v-else>
            <path :d="path(numbers[i]!)" fill="none" stroke="currentColor" :stroke-width="strokes[s.look]" stroke-linejoin="round" :stroke-dasharray="dashes[s.look]" />
            <template v-for="(v, n) in s.look === 'guide' ? [] : numbers[i]" :key="n">
              <template v-if="v !== undefined && (n % markers === 0 || n === at)">
                <circle v-if="s.look === 'main'" :cx="x(n)" :cy="y(v)" r="4" fill="currentColor" />
                <path v-else-if="s.look === 'middle'" :d="`M${x(n)} ${y(v) - 6}l6 6-6 6-6-6z`" fill="currentColor" />
                <rect v-else :x="x(n) - 4" :y="y(v) - 4" width="8" height="8" fill="currentColor" />
              </template>
            </template>
          </template>
        </g>
      </svg>
      <!-- The table has the same for people who don't point. -->
      <div v-if="at !== undefined && labels[at]" aria-hidden="true" :dir="locale === 'he' ? 'rtl' : 'ltr'" class="pointer-events-none absolute top-0 max-w-48 rounded border border-rule bg-bg p-2 text-sm wrap-anywhere"
        :style="x(at) > width / 2 ? { right: `${width - x(at) + 10}px` } : { left: `${x(at) + 10}px` }">
        <p class="text-muted">{{ labels[at]!.long }}</p>
        <p v-for="s in series" :key="s.name"><span class="font-bold">{{ show(s.values[at]) }}</span> {{ s.name }}</p>
      </div>
    </div>
    <AppButton class="mt-3" :aria-label="`${tableLabel} · ${title}`" @click="table = !table">{{ tableLabel }}</AppButton>
    <table v-if="table" class="mt-3 w-full max-w-3xl table-fixed text-start text-sm wrap-anywhere">
      <caption class="sr-only">{{ title }}</caption>
      <thead>
        <tr class="border-b-2 border-rule">
          <th scope="col" class="py-2 pe-2 text-start">{{ axis }}</th>
          <th v-for="s in series" :key="s.name" scope="col" class="py-2 ps-2 text-end">{{ s.name }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(label, n) in labels" :key="n" class="border-b border-hair">
          <th scope="row" class="py-2 pe-2 text-start font-normal">{{ label.long }}</th>
          <td v-for="s in series" :key="s.name" class="py-2 ps-2 text-end">{{ show(s.values[n]) }}</td>
        </tr>
      </tbody>
    </table>
  </figure>
</template>

<style scoped>
/* A system with forced colors doesn't change those of a drawing by itself. */
@media (forced-colors: active) {
  svg :is(g, line),
  svg {
    color: CanvasText;
  }
}
</style>
