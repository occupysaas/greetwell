<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AppDialog from '../ui/AppDialog.vue'
import CheckBox from '../ui/CheckBox.vue'
import { keysOn } from './keys'

const open = defineModel<boolean>('open', { required: true })
const { t } = useI18n()
const keys = [['/', 'search'], ['J', 'next'], ['K', 'previous'], ['Enter', 'open'], ['R', 'reply'], ['N', 'note'], ['Q', 'saved'], ['A', 'assign'], ['S', 'snooze'], ['E', 'close'], ['?', 'help'], ['Ctrl+Enter', 'send'], ['Esc', 'leave']] as const
</script>

<template>
  <AppDialog v-model:open="open" :title="t('keys.title')">
    <CheckBox v-model="keysOn" :label="t('keys.on')" :hint="t('keys.onHint')" />
    <dl class="mt-4 grid grid-cols-[auto_1fr] items-center gap-x-4 gap-y-2">
      <template v-for="[key, does] in keys" :key="key">
        <dt><kbd dir="ltr" class="rounded border border-rule bg-tag px-2 py-1 font-mono text-sm">{{ key }}</kbd></dt>
        <dd>{{ t(`keys.${does}`) }}</dd>
      </template>
    </dl>
  </AppDialog>
</template>
