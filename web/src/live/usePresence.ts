import { onScopeDispose, ref, watch } from 'vue'
import { api, type Schemas } from '../api/client'
import { listen } from './connection'

export type Person = Schemas['PresentPeople']['people'][number]
const every = 20_000

/** Tells colleagues that this person has something open, and returns who else has. It
 * doesn't count while the tab is hidden. */
export function usePresence(subject: () => Schemas['Presence']['subject'], writing: () => boolean, toCustomer = () => false) {
  const people = ref<Person[]>([])
  const id = [...crypto.getRandomValues(new Uint8Array(12))].map((b) => b.toString(16).padStart(2, '0')).join('')
  let timer: ReturnType<typeof setInterval> | undefined
  let latest = 0

  async function enter() {
    if (document.hidden) return
    const mine = ++latest
    const { data } = await api.PUT('/api/greetwell/1/presence/{id}', {
      params: { path: { id } }, body: { subject: subject(), doing: writing() ? 'writing' : 'reading', ...(toCustomer() && { toCustomer: true }) },
    }).catch(() => ({ data: undefined }))
    if (mine === latest) people.value = data?.people ?? []
  }
  function leave() {
    latest++
    people.value = []
    // It still arrives when the page closes.
    void api.DELETE('/api/greetwell/1/presence/{id}', { params: { path: { id } }, keepalive: true }).catch(() => {})
  }
  function follow() {
    clearInterval(timer)
    if (document.hidden) return leave()
    timer = setInterval(enter, every)
    void enter()
  }
  watch([() => `${subject().kind}:${subject().id}`, writing, toCustomer], follow, { immediate: true })
  const forget = listen((change) => {
    if (change.kind === 'resync' || (change.kind === 'presence' && change.id === `${subject().kind}:${subject().id}`)) void enter()
  })
  document.addEventListener('visibilitychange', follow)
  addEventListener('pagehide', leave)
  onScopeDispose(() => {
    clearInterval(timer)
    forget()
    document.removeEventListener('visibilitychange', follow)
    removeEventListener('pagehide', leave)
    leave()
  })
  return people
}

export function useVisitorTyping(id: string, message: () => string | undefined) {
  const typing = ref(false)
  let timer: ReturnType<typeof setTimeout> | undefined
  function stop() {
    clearTimeout(timer)
    typing.value = false
  }
  watch(message, stop)
  const forget = listen((change) => {
    if (change.kind !== 'typing') return
    if (change.id === id + ':0') stop()
    if (change.id === id + ':1') {
      clearTimeout(timer)
      typing.value = true
      timer = setTimeout(stop, 8000)
    }
  })
  onScopeDispose(() => {
    forget()
    stop()
  })
  return typing
}
