<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'

type Collection = Schemas['HelpCollection']

const props = defineProps<{ collection?: Collection; collections: Collection[] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()

const values = reactive({ name: '', description: '', parentId: '' })
let before = ''
const nameError = ref('')

watch(open, (shown) => {
  if (!shown) return
  values.name = props.collection?.name ?? ''
  values.description = props.collection?.description ?? ''
  values.parentId = props.collection?.parentId ?? ''
  before = JSON.stringify(values)
  nameError.value = ''
}, { immediate: true })

const dirty = computed(() => JSON.stringify(values) !== before)

const parentOptions = computed(() => {
  const blocked = new Set<string>()
  const selfId = props.collection?.id
  if (selfId) {
    blocked.add(selfId)
    let added = true
    while (added) {
      added = false
      for (const c of props.collections) {
        if (c.parentId && blocked.has(c.parentId) && !blocked.has(c.id)) {
          blocked.add(c.id)
          added = true
        }
      }
    }
  }
  return [
    { value: '', label: t('help.noParent') },
    ...props.collections
      .filter((c) => !blocked.has(c.id))
      .map((c) => ({ value: c.id, label: c.name })),
  ]
})

function save() {
  nameError.value = values.name.trim() ? '' : t('help.collectionNameMissing')
  if (nameError.value) return
  const body = {
    name: values.name.trim(),
    description: values.description.trim(),
    parentId: values.parentId || null,
  }
  return props.collection
    ? api.PUT('/api/greetwell/1/help/collections/{id}', { params: { path: { id: props.collection.id } }, body })
    : api.POST('/api/greetwell/1/help/collections', { body })
}
</script>

<template>
  <FormDialog
    v-model:open="open"
    :title="collection ? t('help.editCollection') : t('help.addCollection')"
    :dirty="dirty"
    :save="save"
    @saved="emit('saved')"
  >
    <FormField :label="t('help.collectionName')" :error="nameError">
      <TextInput v-model="values.name" autocomplete="off" maxlength="255" dir="auto" />
    </FormField>
    <FormField :label="t('help.collectionDescription')">
      <TextArea v-model="values.description" rows="3" maxlength="2000" dir="auto" />
    </FormField>
    <FormField :label="t('help.parentCollection')">
      <SelectInput v-model="values.parentId" :options="parentOptions" />
    </FormField>
  </FormDialog>
</template>
