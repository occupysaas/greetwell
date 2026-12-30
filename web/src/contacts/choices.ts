import { ref } from 'vue'
import { api, type Schemas } from '../api/client'
import type { Search } from '../ui/search'
import { companyName, nameOf } from './text'

/** Searches for SearchInput. The address tells people with one name apart. */
export const searchContacts: Search = async (text, signal) => {
  const { data } = await api.GET('/api/greetwell/1/contacts', { params: { query: { q: text } }, signal })
  if (!data) throw new Error()
  return { options: data.contacts.map((c) => ({ value: c.id, label: c.name && c.email ? `${c.name} (${c.email})` : nameOf(c) })), more: !!data.next }
}
export const searchCompanies: Search = async (text, signal) => {
  const { data } = await api.GET('/api/greetwell/1/companies', { params: { query: { q: text } }, signal })
  if (!data) throw new Error()
  return { options: data.companies.map((c) => ({ value: c.id, label: companyName(c) })), more: !!data.next }
}

/** Everyone who can own a contact. */
export function useTeammates() {
  const teammates = ref<Schemas['admin'][]>([])
  void api.GET('/admins').then(({ data }) => (teammates.value = data?.admins ?? [])).catch(() => {})
  return teammates
}
