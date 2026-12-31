<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AttributeFields from '../contacts/AttributeFields.vue'
import { attributeFacts, useAttributeForm, useAttributes, type Values } from '../contacts/attributes'
import AppButton from '../ui/AppButton.vue'
import FormDialog from '../ui/FormDialog.vue'

// The custom attributes of a conversation, and a form to change them.
const props = defineProps<{ id: string; values: Values; editable: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const { attributes, load } = useAttributes('conversation')
void load()
const facts = computed(() => attributeFacts(attributes.value, props.values))
const mayEdit = computed(() => props.editable && attributes.value.some((a) => !a.archived))

const editing = ref(false)
const form = useAttributeForm('conversation')
const { dirty } = form
watch(editing, (open) => open && void form.start(props.values))
function save() {
  const custom_attributes = form.read()
  if (!custom_attributes) return
  const body = { custom_attributes } as Schemas['update_conversation_request']
  return api.PUT('/conversations/{conversation_id}', { params: { path: { conversation_id: Number(props.id) } }, body }).then((reply) => {
    form.refuse(reply.error)
    return reply
  })
}
const refused = () => form.problems.value.size > 0
</script>

<template>
  <section v-if="facts.length || mayEdit" :aria-label="t('c2.attributesTitle')" class="flex flex-wrap items-center gap-x-6 gap-y-2 text-sm">
    <dl v-if="facts.length" class="flex min-w-0 flex-wrap gap-x-6 gap-y-1">
      <div v-for="f in facts" :key="f.key" class="flex min-w-0 flex-wrap gap-x-2">
        <dt class="text-muted wrap-anywhere"><bdi>{{ f.label }}</bdi>:</dt>
        <dd class="min-w-0 font-bold wrap-anywhere"><bdi>{{ f.value }}</bdi></dd>
      </div>
    </dl>
    <AppButton v-if="mayEdit" @click="editing = true">{{ t('c2.editAttributes') }}</AppButton>
    <FormDialog v-model:open="editing" :title="t('c2.editAttributes')" :dirty="dirty" :save="save" :refused="refused" @saved="emit('changed')">
      <AttributeFields :form="form" />
    </FormDialog>
  </section>
</template>
