<script setup lang="ts">
import { useI18n } from 'vue-i18n'

// One number, with that of the period before. With `leads`, a click shows what is behind it.
const { label, value, before, note, leads } = defineProps<{ label: string; value: string; before?: string; note?: string; leads?: boolean }>()
defineEmits<{ show: [] }>()
const { t } = useI18n()
</script>

<template>
  <div class="min-w-0 rounded border border-hair p-4">
    <dt class="wrap-anywhere">{{ label }}</dt>
    <dd>
      <button v-if="leads" type="button" class="min-h-11 cursor-pointer text-start text-2xl font-bold text-accent underline underline-offset-4 hover:text-accent-hover"
        :aria-label="`${value} · ${t('reports.show', { label })}`" @click="$emit('show')">{{ value }}</button>
      <p v-else class="flex min-h-11 items-center text-2xl font-bold">{{ value }}</p>
      <p v-if="note" class="text-sm">{{ note }}</p>
      <p v-if="before !== undefined" class="text-sm text-muted">{{ t('reports.before', { value: before }) }}</p>
    </dd>
  </div>
</template>
