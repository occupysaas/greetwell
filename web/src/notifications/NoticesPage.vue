<script setup lang="ts">
import { ref, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import PageHeader from '../ui/PageHeader.vue'
import AppButton from '../ui/AppButton.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import { useTabs } from '../ui/tabs'
import NoticeList from './NoticeList.vue'
import { useNoticesStore } from './store'

const { t } = useI18n()
const notices = useNoticesStore()
const tab = ref('unread')
useTabs(() => [{ key: 'unread', label: t('notices.unread') }, { key: 'all', label: t('notices.all') }], tab)
const unread = useTemplateRef('unread')
const all = useTemplateRef('all')
const readAll = () => (tab.value === 'unread' ? unread : all).value?.readAll()
</script>

<template>
  <PageHeader :title="t('notices.title')"><AppButton v-if="notices.unread" @click="readAll">{{ t('notices.readAll') }}</AppButton></PageHeader>
  <TabList :label="t('notices.title')" />
  <TabPanel tab="unread" class="pt-4"><NoticeList ref="unread" unread /></TabPanel>
  <TabPanel tab="all" class="pt-4"><NoticeList ref="all" /></TabPanel>
</template>
