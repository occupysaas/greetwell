<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import IconButton from '../ui/IconButton.vue'
import SelectInput from '../ui/SelectInput.vue'

// Inline tag bar for contacts, companies, and conversations.
const props = defineProps<{
  tags: readonly { id: string; name: string }[]
  editable: boolean
  attach: (tagId: string) => Promise<boolean>
  detach: (tagId: string) => Promise<boolean>
}>()
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()

const allTags = shallowRef<Schemas['tag'][]>([])
const picked = ref('')
const busy = ref(false)
const failed = ref(false)

async function loadTags() {
  const { data } = await api.GET('/tags').catch(() => ({ data: undefined }))
  allTags.value = data?.data ?? []
}
onMounted(loadTags)

const available = computed(() => {
  const has = new Set(props.tags.map((x) => x.id))
  return allTags.value.filter((x) => x.id && !has.has(x.id))
})

async function add() {
  if (!picked.value || busy.value) return
  busy.value = true
  failed.value = false
  const ok = await props.attach(picked.value).catch(() => false)
  busy.value = false
  failed.value = !ok
  if (ok) {
    picked.value = ''
    emit('changed')
  }
}

async function remove(id: string) {
  if (busy.value) return
  busy.value = true
  failed.value = false
  const ok = await props.detach(id).catch(() => false)
  busy.value = false
  failed.value = !ok
  if (ok) emit('changed')
}
</script>

<template>
  <div class="grid gap-2">
    <h3 class="font-bold">{{ t('c2.tagsTitle') }}</h3>
    <div class="flex flex-wrap items-center gap-2">
      <span v-if="!tags.length" class="text-muted">{{ t('c2.noTagsAttached') }}</span>
      <span v-for="one in tags" :key="one.id" class="inline-flex items-center gap-1 rounded bg-tag px-2 py-0.5 text-sm">
        <bdi>{{ one.name }}</bdi>
        <IconButton v-if="editable" icon="close" :label="t('picker.remove', { name: one.name })" @click="remove(one.id)" />
      </span>
    </div>
    <div v-if="editable && available.length" class="flex flex-wrap items-end gap-2">
      <SelectInput v-model="picked" :aria-label="t('c2.addTag')" :options="[{ value: '', label: t('c2.chooseTag') }, ...available.map((x) => ({ value: x.id!, label: x.name! }))]" />
      <AppButton :disabled="!picked || busy" @click="add">{{ t('action.add') }}</AppButton>
    </div>
    <p v-if="failed" role="alert" class="font-bold text-accent">{{ t('error.connection') }}</p>
  </div>
</template>
