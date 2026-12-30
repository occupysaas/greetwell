<script setup lang="ts">
import { useI18n } from 'vue-i18n'
defineProps<{ role?: string; archived: boolean; blocked: boolean }>()
const { t } = useI18n()
</script>

<template>
  <span class="flex flex-wrap gap-2 text-sm font-bold">
    <span v-if="role" class="rounded bg-tag px-2 py-1">{{ role === 'user' ? t('contacts.user') : t('contacts.lead') }}</span>
    <span v-if="archived" class="rounded bg-tag px-2 py-1">{{ t('contacts.archived') }}</span>
    <span v-if="blocked" class="rounded bg-accent-soft px-2 py-1">{{ t('contacts.blocked') }}</span>
  </span>
</template>
