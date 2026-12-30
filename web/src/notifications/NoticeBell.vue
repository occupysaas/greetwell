<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import IconButton from '../ui/IconButton.vue'
import { useNoticesStore } from './store'

const { t } = useI18n()
const notices = useNoticesStore()
</script>

<template>
  <span class="relative inline-flex">
    <IconButton to="/notifications" icon="bell" :label="notices.unread ? t('notices.bell', { count: notices.shown }) : t('notices.title')" />
    <span v-if="notices.unread" aria-hidden="true" class="pointer-events-none absolute end-0 top-0 min-w-5 rounded-full bg-white px-1 text-center text-xs leading-5 font-bold text-black">{{ notices.shown }}</span>
  </span>
</template>
