<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import PageHeader from '../ui/PageHeader.vue'
const { t } = useI18n()
const session = useSessionStore()
</script>

<template>
  <PageHeader :title="t('home.welcome')" />
  <EmptyState v-if="session.user?.access.conversations !== 'none'" :title="t('home.inbox')" :text="t('home.inboxText')"><AppButton to="/inbox">{{ t('home.openInbox') }}</AppButton></EmptyState>
  <EmptyState v-else :title="t('home.empty')" :text="t('home.emptyText')" />
</template>
