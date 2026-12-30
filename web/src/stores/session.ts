import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api, onRefused, type Schemas, type User } from '../api/client'

/** Who is signed in. The router loads it before the first page. It only decides
 * what to show: the server checks every request itself. */
export const useSessionStore = defineStore('session', () => {
  const status = ref<'unknown' | 'signedOut' | 'signedIn' | 'failed'>('unknown')
  const user = ref<User>()

  function set(who: User | null) {
    status.value = who ? 'signedIn' : 'signedOut'
    user.value = who ?? undefined
  }
  // The session can end while a page is open. Any refused request shows that.
  onRefused(() => set(null))

  async function load() {
    const { data } = await api.GET('/api/greetwell/1/session').catch(() => ({ data: undefined }))
    if (data) set(data.user)
    else status.value = 'failed'
  }

  async function signIn(email: string, password: string): Promise<'done' | 'wrong' | 'limited' | 'failed'> {
    try {
      const { data, response } = await api.POST('/api/greetwell/1/session', { body: { email, password } })
      if (data) set(data.user)
      return data ? 'done' : response.status === 401 ? 'wrong' : response.status === 429 ? 'limited' : 'failed'
    } catch {
      return 'failed'
    }
  }

  /** Says whether it worked, so nobody walks away from an open session. With `url`,
   * the browser should go there to sign out at the provider too. */
  async function signOut(): Promise<{ done: boolean; url?: string }> {
    const { data } = await api.DELETE('/api/greetwell/1/session').catch(() => ({ data: undefined }))
    if (data) set(null)
    return { done: !!data, url: data?.url }
  }

  /** Notices when the session is over, or its rights changed. If the server can't say, nothing changes. */
  async function check() {
    const { data } = await api.GET('/api/greetwell/1/session').catch(() => ({ data: undefined }))
    if (data) set(data.user)
  }

  const may = (permission: Schemas['Permission']) => !!user.value?.access.permissions.includes(permission)

  return { status, user, load, check, may, signIn, signOut }
})
