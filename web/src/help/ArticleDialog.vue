<script setup lang="ts">
import { computed, reactive, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import ArticleEditor from './ArticleEditor.vue'

type Article = Schemas['HelpArticle']
type Collection = Schemas['HelpCollection']

const props = defineProps<{ article?: Article; collections: Collection[] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()

const editor = useTemplateRef<InstanceType<typeof ArticleEditor>>('editor')
const editorKey = ref(0)
const bodyDirty = ref(false)
const values = reactive({
  title: '',
  description: '',
  collectionId: '',
  state: 'draft' as string,
})
const initialHtml = ref('')
let before = ''
const titleError = ref('')

watch(open, (shown) => {
  if (!shown) return
  values.title = props.article?.title ?? ''
  values.description = props.article?.description ?? ''
  values.collectionId = props.article?.collectionId ?? ''
  values.state = props.article?.state ?? 'draft'
  initialHtml.value = props.article?.bodyHtml ?? ''
  bodyDirty.value = false
  editorKey.value++
  before = JSON.stringify(values)
  titleError.value = ''
}, { immediate: true })

const dirty = computed(() => bodyDirty.value || JSON.stringify(values) !== before)

const collectionOptions = computed(() => [
  { value: '', label: t('help.uncategorized') },
  ...props.collections.map((c) => ({ value: c.id, label: c.name })),
])

const stateOptions = computed(() => [
  { value: 'draft', label: t('help.stateDraft') },
  { value: 'published', label: t('help.statePublished') },
])

function save() {
  titleError.value = values.title.trim() ? '' : t('help.articleTitleMissing')
  if (titleError.value) return
  const body = {
    title: values.title.trim(),
    description: values.description.trim(),
    // Without a change the text stays as it is, also what the editor doesn't know.
    ...(bodyDirty.value && editor.value && { bodyHtml: editor.value.read() }),
    state: (values.state === 'published' ? 'published' : 'draft') as 'draft' | 'published',
    collectionId: values.collectionId || null,
  }
  return props.article
    ? api.PUT('/api/greetwell/1/help/articles/{id}', { params: { path: { id: props.article.id } }, body })
    : api.POST('/api/greetwell/1/help/articles', { body })
}
</script>

<template>
  <FormDialog
    v-model:open="open"
    large
    :title="article ? t('help.editArticle') : t('help.addArticle')"
    :dirty="dirty"
    :save="save"
    @saved="emit('saved')"
  >
    <FormField :label="t('help.articleTitle')" :error="titleError">
      <TextInput v-model="values.title" autocomplete="off" maxlength="255" dir="auto" />
    </FormField>
    <FormField :label="t('help.articleDescription')">
      <TextInput v-model="values.description" autocomplete="off" maxlength="1000" dir="auto" />
    </FormField>
    <FormRow>
      <FormField :label="t('help.collection')">
        <SelectInput v-model="values.collectionId" :options="collectionOptions" />
      </FormField>
      <FormField :label="t('help.state')">
        <SelectInput v-model="values.state" :options="stateOptions" />
      </FormField>
    </FormRow>
    <FormField :label="t('help.articleBody')">
      <ArticleEditor
        v-if="open"
        :key="editorKey"
        ref="editor"
        :initial-html="initialHtml"
        :label="t('help.articleBody')"
        @change="bodyDirty = true"
      />
    </FormField>
  </FormDialog>
</template>
