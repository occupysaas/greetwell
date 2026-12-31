import { computed, ref, shallowRef } from 'vue'
import { api, type Schemas } from '../api/client'
import { i18n } from '../i18n'

export type Attribute = Schemas['data_attribute']
export type Values = Record<string, unknown>
type Model = 'contact' | 'company' | 'conversation'

const has = (values: Values, name: string) => Object.hasOwn(values, name) && values[name] !== null
/** A date is a day without a place, so it is the same one everywhere. */
const day = (seconds: number) => new Date(seconds * 1000).toISOString().slice(0, 10)

/** A value as people read it. */
export function attributeText(attribute: Attribute | undefined, value: unknown) {
  if (typeof value === 'boolean') return i18n.global.t(value ? 'contacts.yes' : 'c2.no')
  if (attribute?.data_type === 'date' && typeof value === 'number') return new Intl.DateTimeFormat(i18n.global.locale.value, { dateStyle: 'medium', timeZone: 'UTC' }).format(value * 1000)
  return String(value)
}
/** The values that are set, in the order of the attributes. */
export function attributeFacts(attributes: readonly Attribute[], values: Values): { key: string; label: string; value: string; href?: undefined }[] {
  const known = attributes.filter((a) => has(values, a.name!)).map((a) => ({ key: a.full_name!, label: a.label || a.name!, value: attributeText(a, values[a.name!]) }))
  const others = Object.keys(values).filter((name) => has(values, name) && !attributes.some((a) => a.name === name))
  return [...known, ...others.map((name) => ({ key: `custom_attributes.${name}`, label: name, value: attributeText(undefined, values[name]) }))]
}

/** A value as a form has it. */
export const attributeInput = (attribute: Attribute, value: unknown) => (value === undefined || value === null ? '' : attribute.data_type === 'date' && typeof value === 'number' ? day(value) : String(value))
/** What a form has, as the API takes it. Nothing removes the value, and undefined says that it is wrong. */
export function attributeValue(attribute: Attribute, input: string) {
  const text = input.trim()
  if (!text) return null
  switch (attribute.data_type) {
    case 'integer': return /^-?\d+$/.test(text) && Number.isSafeInteger(Number(text)) ? Number(text) : undefined
    case 'float': return /^-?\d+(\.\d+)?$/.test(text) && Number.isFinite(Number(text)) ? Number(text) : undefined
    case 'boolean': return text === 'true'
    case 'date': {
      const at = /^\d{4}-\d{2}-\d{2}$/.test(text) ? Date.parse(`${text}T00:00:00Z`) / 1000 : NaN
      return at >= 0 ? at : undefined
    }
  }
  return text
}

/** The custom attributes of a model. Archived ones still have values that are shown. */
export function useAttributes(model: Model) {
  const attributes = shallowRef<Attribute[]>([])
  const failed = ref(false)
  async function load() {
    const reply = await api.GET('/data_attributes', { params: { query: { model, include_archived: true } } }).catch(() => undefined)
    failed.value = !reply?.data
    if (reply?.data) attributes.value = (reply.data.data ?? []).filter((a) => a.custom)
  }
  return { attributes, failed, load }
}

/** The part of a form that changes custom attributes. AttributeFields shows it. */
export function useAttributeForm(model: Model) {
  const { attributes, failed, load } = useAttributes(model)
  const shown = shallowRef<Attribute[]>([])
  // Maps, because an attribute can have any name, also __proto__.
  const values = ref(new Map<string, string>())
  const before = shallowRef(new Map<string, string>())
  const problems = ref(new Map<string, string>())
  let latest = 0
  async function start(current: Values = {}) {
    const mine = ++latest
    shown.value = []
    values.value = new Map()
    before.value = new Map()
    problems.value = new Map()
    await load()
    if (mine !== latest) return
    before.value = new Map(attributes.value.map((a) => [a.name!, attributeInput(a, has(current, a.name!) ? current[a.name!] : undefined)]))
    values.value = new Map(before.value)
    shown.value = attributes.value.filter((a) => !a.archived)
  }
  const changed = () => shown.value.filter((a) => values.value.get(a.name!) !== before.value.get(a.name!))
  const dirty = computed(() => changed().length > 0)
  /** Only what changed, so that nobody else's change is lost. Nothing if something is wrong. */
  function read(): Values | undefined {
    problems.value = new Map()
    const all = changed().map((a) => [a, attributeValue(a, values.value.get(a.name!) ?? '')] as const)
    for (const [a, value] of all) {
      if (value === undefined) problems.value.set(a.name!, i18n.global.t(a.data_type === 'integer' ? 'companies.sizeWrong' : a.data_type === 'float' ? 'c2.numberWrong' : 'contacts.valueWrong'))
    }
    return problems.value.size ? undefined : Object.fromEntries(all.map(([a, value]) => [a.name!, value]))
  }
  /** Shows what the server refused. */
  function refuse(error: unknown) {
    for (const { field } of (error as Schemas['error'] | undefined)?.errors ?? []) {
      const name = field?.startsWith('custom_attributes.') ? field.slice('custom_attributes.'.length) : ''
      if (shown.value.some((a) => a.name === name)) problems.value.set(name, i18n.global.t('contacts.valueWrong'))
    }
  }
  return { shown, values, problems, failed, dirty, start, read, refuse }
}
export type AttributeForm = ReturnType<typeof useAttributeForm>
