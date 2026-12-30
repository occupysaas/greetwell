import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'
import { api } from '../api/client'
import { listen } from '../live/connection'
import { useLocaleStore } from '../stores/locale'
import { useSessionStore } from '../stores/session'
import { look, sayVisible } from './popups'

/** How many notifications are unread. It also counts in a tab that nobody sees, because
 * the title of the tab has the number. */
export const useNoticesStore = defineStore('notices', () => {
  const session = useSessionStore()
  const locale = useLocaleStore()
  const unread = ref(0)
  const wanted = computed(() => session.status === 'signedIn' && session.user?.access.conversations !== 'none')

  async function count() {
    const { data } = await api.GET('/api/greetwell/1/notifications/count').catch(() => ({ data: undefined }))
    if (data && wanted.value) unread.value = data.unread
  }
  /** Emails are in the language that was chosen last. */
  const write = (language: string) => wanted.value && api.PUT('/api/greetwell/1/notification-settings', { body: { language } }).catch(() => {})
  async function writeFirst() {
    const { data } = await api.GET('/api/greetwell/1/notification-settings').catch(() => ({ data: undefined }))
    if (data && !data.language) void write(locale.locale)
  }

  sayVisible()
  let timer: ReturnType<typeof setTimeout> | undefined
  listen((change) => {
    if (!wanted.value || (change.kind !== 'notification' && change.kind !== 'resync')) return
    // Several changes in one moment are one question.
    timer ??= setTimeout(() => {
      timer = undefined
      void count()
      void look()
    }, 200)
  })
  watch(wanted, (yes) => {
    unread.value = 0
    if (!yes) return
    void count()
    void writeFirst()
  }, { immediate: true })

  return { unread, shown: computed(() => (unread.value > 99 ? '99+' : String(unread.value))), count, write }
})
