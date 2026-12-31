<script setup lang="ts">
import { useI18n } from 'vue-i18n'

// Says how the numbers above are counted. Each line of the text is a paragraph.
const { text, about } = defineProps<{ text: string; about: string }>()
const { t } = useI18n()
</script>

<template>
  <details class="mt-4 max-w-prose">
    <summary class="min-h-6 w-fit cursor-pointer font-bold text-accent hover:text-accent-hover">{{ t('reports.how') }}<span class="sr-only"> · {{ about }}</span></summary>
    <p v-for="line in text.split('\n')" :key="line" class="mt-2">{{ line }}</p>
  </details>
</template>
