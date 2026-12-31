<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import languagesList from '../locales/languages.json'
import CheckBox from '../ui/CheckBox.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import PickSeveral from '../ui/PickSeveral.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextArea from '../ui/TextArea.vue'
import TextInput from '../ui/TextInput.vue'

type Lang = Schemas['WidgetSettings']['default_language']

const props = defineProps<{ settings: Schemas['WidgetSettings'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()

const languageChoices = languagesList.map((l) => ({ value: l.code, label: `${l.name} (${l.code})` }))

const values = reactive({
  enabled: true,
  accent_color: '#1a56db',
  background_color: '#ffffff',
  position: 'right',
  horizontal_padding: '20',
  vertical_padding: '20',
  title: 'Support',
  greeting: 'Hi! How can we help?',
  default_language: 'en',
  languages: ['en'] as string[],
  allowed_origins: '',
  intercom_compat: false,
})

const errors = reactive<Record<string, string>>({})
let before = ''

watch(open, (shown) => {
  if (!shown) return
  Object.assign(values, {
    enabled: props.settings.enabled,
    accent_color: props.settings.accent_color,
    background_color: props.settings.background_color,
    position: props.settings.position,
    horizontal_padding: String(props.settings.horizontal_padding),
    vertical_padding: String(props.settings.vertical_padding),
    title: props.settings.title,
    greeting: props.settings.greeting,
    default_language: props.settings.default_language,
    languages: [...props.settings.languages],
    allowed_origins: props.settings.allowed_origins.join('\n'),
    intercom_compat: props.settings.intercom_compat,
  })
  for (const k of Object.keys(errors)) delete errors[k]
  before = JSON.stringify(values)
}, { immediate: true })

const dirty = computed(() => JSON.stringify(values) !== before)
const positionOptions = computed(() => [
  { value: 'right', label: t('widget.pos_right') },
  { value: 'left', label: t('widget.pos_left') },
])
const defaultLangOptions = computed(() =>
  languageChoices.filter((l) => values.languages.includes(l.value)),
)

const hexRe = /^#[0-9a-fA-F]{6}$/
const padVal = (raw: string) => (/^\d{1,3}$/.test(raw.trim()) ? Number(raw.trim()) : -1)
const hasControl = (s: string, allowNewline: boolean) => {
  for (const ch of s) {
    if (allowNewline && ch === '\n') continue
    const c = ch.codePointAt(0) ?? 0
    if (c < 0x20 || (c >= 0x7f && c <= 0x9f) || (c >= 0x202a && c <= 0x202e) || (c >= 0x2066 && c <= 0x2069)) return true
  }
  return false
}
const isValidOrigin = (raw: string) => {
  const s = raw.trim()
  if (!s || s.length > 255 || hasControl(s, false) || s.includes('*')) return false
  try {
    const u = new URL(s)
    if ((u.protocol !== 'https:' && u.protocol !== 'http:') || !u.hostname || u.username || u.password) return false
    if ((u.pathname && u.pathname !== '/') || u.search || u.hash) return false
    return s.toLowerCase() === `${u.protocol}//${u.host.toLowerCase()}`
  } catch {
    return false
  }
}

function refused(status: number) {
  return status === 400 && Object.keys(errors).length > 0
}

function save() {
  for (const k of Object.keys(errors)) delete errors[k]
  const accent = values.accent_color.trim().toLowerCase()
  const bg = values.background_color.trim().toLowerCase()
  const hp = padVal(values.horizontal_padding)
  const vp = padVal(values.vertical_padding)
  const title = values.title.trim()
  const greeting = values.greeting.trim()
  const langs = [...new Set(values.languages)] as Lang[]
  const origins = values.allowed_origins
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean)

  if (!hexRe.test(accent)) errors.accent_color = t('widget.hexWrong')
  if (!hexRe.test(bg)) errors.background_color = t('widget.hexWrong')
  if (hp < 0 || hp > 200) errors.horizontal_padding = t('widget.paddingWrong')
  if (vp < 0 || vp > 200) errors.vertical_padding = t('widget.paddingWrong')
  if (!title || title.length > 80 || hasControl(title, false)) errors.title = t('widget.titleWrong')
  if (greeting.length > 300 || hasControl(greeting, true)) errors.greeting = t('widget.greetingWrong')
  if (langs.length === 0) errors.languages = t('widget.languagesWrong')
  else if (!langs.includes(values.default_language as Lang)) values.default_language = langs[0]!
  if (origins.length > 50 || origins.some((o) => !isValidOrigin(o))) errors.allowed_origins = t('widget.originsWrong')
  if (Object.keys(errors).length > 0) return

  return api.PUT('/api/greetwell/1/widget/settings', {
    body: {
      enabled: values.enabled,
      accent_color: accent,
      background_color: bg,
      position: (values.position === 'left' ? 'left' : 'right') as 'left' | 'right',
      horizontal_padding: hp,
      vertical_padding: vp,
      title,
      greeting,
      default_language: values.default_language as Lang,
      languages: langs,
      allowed_origins: origins,
      intercom_compat: values.intercom_compat,
    },
  }).then((reply) => {
    if (reply.response.status === 400) {
      const fields = (reply.error as { error?: { fields?: Record<string, string> } } | undefined)?.error?.fields
      if (fields && typeof fields === 'object') {
        const map: Record<string, string> = {
          accent_color: t('widget.hexWrong'),
          background_color: t('widget.hexWrong'),
          horizontal_padding: t('widget.paddingWrong'),
          vertical_padding: t('widget.paddingWrong'),
          title: t('widget.titleWrong'),
          greeting: t('widget.greetingWrong'),
          languages: t('widget.languagesWrong'),
          allowed_origins: t('widget.originsWrong'),
        }
        for (const [k, msg] of Object.entries(fields)) {
          errors[k] = map[k] ?? msg
        }
      }
    }
    return reply
  })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('widget.heading')" :dirty="dirty" :save="save" :refused="refused" @saved="emit('saved')">
    <CheckBox v-model="values.enabled" :label="t('widget.enabled')" :hint="t('widget.enabledHint')" />
    <FormRow>
      <FormField :label="t('widget.accentColor')" :error="errors.accent_color">
        <TextInput v-model="values.accent_color" autocomplete="off" maxlength="7" />
      </FormField>
      <FormField :label="t('widget.backgroundColor')" :error="errors.background_color">
        <TextInput v-model="values.background_color" autocomplete="off" maxlength="7" />
      </FormField>
    </FormRow>
    <FormRow>
      <FormField :label="t('widget.position')">
        <SelectInput v-model="values.position" :options="positionOptions" />
      </FormField>
      <FormField :label="t('widget.horizontalPadding')" :error="errors.horizontal_padding">
        <TextInput v-model="values.horizontal_padding" inputmode="numeric" autocomplete="off" maxlength="3" />
      </FormField>
      <FormField :label="t('widget.verticalPadding')" :error="errors.vertical_padding">
        <TextInput v-model="values.vertical_padding" inputmode="numeric" autocomplete="off" maxlength="3" />
      </FormField>
    </FormRow>
    <FormField :label="t('widget.titleField')" :error="errors.title">
      <TextInput v-model="values.title" autocomplete="off" maxlength="80" />
    </FormField>
    <FormField :label="t('widget.greetingField')" :error="errors.greeting">
      <TextArea v-model="values.greeting" maxlength="300" />
    </FormField>
    <PickSeveral v-model="values.languages" :label="t('widget.languages')" :options="languageChoices" :error="errors.languages" />
    <FormField v-if="defaultLangOptions.length" :label="t('widget.defaultLanguage')">
      <SelectInput v-model="values.default_language" :options="defaultLangOptions" />
    </FormField>
    <FormField :label="t('widget.allowedOrigins')" :hint="t('widget.allowedOriginsHint')" :error="errors.allowed_origins">
      <TextArea v-model="values.allowed_origins" />
    </FormField>
    <CheckBox v-model="values.intercom_compat" :label="t('widget.intercomCompat')" :hint="t('widget.intercomCompatHint')" />
  </FormDialog>
</template>
