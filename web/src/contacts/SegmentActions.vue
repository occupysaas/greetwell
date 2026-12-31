<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import SegmentDialog from './SegmentDialog.vue'

// Changes or deletes the segment that a list is narrowed down to.
const props = defineProps<{ segment: Schemas['SavedSegment'] }>()
const emit = defineEmits<{ saved: []; gone: [] }>()
const { t } = useI18n()
const editing = ref(false)
const deleting = ref(false)
const remove = () => api.DELETE('/api/greetwell/1/segments/{id}', { params: { path: { id: props.segment.id } } })
</script>

<template>
  <div class="mb-4 flex flex-wrap gap-2">
    <AppButton @click="editing = true">{{ t('c2.editSegment') }}</AppButton>
    <AppButton variant="danger" @click="deleting = true">{{ t('c2.deleteSegment') }}</AppButton>
    <SegmentDialog v-model:open="editing" :model="segment.model" :segment="segment" @saved="emit('saved')" />
    <ConfirmDialog v-model:open="deleting" :title="t('c2.deleteSegment')" :text="t('c2.deleteSegmentText', { name: segment.name })" :action="t('action.delete')" :act="remove" @done="emit('gone')" />
  </div>
</template>
