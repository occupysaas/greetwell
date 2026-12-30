<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Person } from './usePresence'
defineProps<{ people: Person[] }>()
const { t } = useI18n()
</script>

<template>
  <!-- It stays in the page when empty, so that screen readers notice who comes. -->
  <div role="status" class="flex flex-wrap gap-2">
    <span v-for="p in people" :key="p.id" class="rounded bg-accent-soft px-2 py-1 text-sm font-bold wrap-anywhere">{{ t(p.doing === 'writing' ? 'live.writing' : 'live.here', { name: p.name }) }}</span>
  </div>
</template>
