import { ref } from 'vue'
import { api } from '../api/client'
import { i18n } from '../i18n'
import { router } from '../router'
import { noticeLink, noticeText, type Notice } from './text'

// Pop-ups of the browser, from a tab that is open but that nobody sees.
const chosen = 'greetwell.popups'
const known = 'greetwell.popups.known'
const visible = 'greetwell.visible'

/** Phones only have them for installed apps. Locks, like the pop-ups, need HTTPS or this computer. */
const possible = () => globalThis.isSecureContext && 'Notification' in window && !!navigator.locks && !/Android/i.test(navigator.userAgent)
function stored(key: string) {
  try {
    return localStorage.getItem(key)
  } catch {
    return null // storage can be blocked
  }
}
function store(key: string, value: string) {
  try {
    localStorage.setItem(key, value)
  } catch {
    // Without storage they stay off.
  }
}
function find() {
  if (!possible()) return 'never'
  if (Notification.permission === 'denied') return 'blocked'
  return stored(chosen) === 'on' && Notification.permission === 'granted' ? 'on' : 'off'
}
export const popups = ref<'never' | 'blocked' | 'on' | 'off'>(find())

/** Asks the browser for permission. That only works after a click. */
export async function turnOn() {
  if ((await Notification.requestPermission()) === 'granted') {
    store(chosen, 'on')
    await look(true)
  }
  popups.value = find()
}
export function turnOff() {
  store(chosen, 'off')
  popups.value = find()
}

/** What is new since the last look: `before` has how often each happened. */
export const fresh = (unread: readonly Notice[], before: Record<string, number>) => unread.filter((n) => n.alert && n.count > (before[n.id] ?? 0))

const open = new Map<string, Notification>()
function show(tag: string, text: string, to: Parameters<typeof router.push>[0]) {
  const { locale } = i18n.global
  const popup = new Notification(text, { tag, lang: locale.value, dir: document.documentElement.dir as 'ltr' | 'rtl' })
  open.set(tag, popup)
  popup.onclick = () => {
    window.focus()
    void router.push(to)
    popup.close()
  }
}

/** Shows what is new, unless someone sees a tab of Greetwell. One tab at a time does this,
 * and all remember what was shown, so nothing shows twice. */
export async function look(quietly = false) {
  popups.value = find()
  if (!quietly && popups.value !== 'on') return
  await navigator.locks.request(chosen, async () => {
    const { data } = await api.GET('/api/greetwell/1/notifications', { params: { query: { unread: 'true' } } }).catch(() => ({ data: undefined }))
    if (!data) return
    const news = fresh(data.notifications, JSON.parse(stored(known) ?? '{}') as Record<string, number>)
    store(known, JSON.stringify(Object.fromEntries(data.notifications.map((n) => [n.id, n.count]))))
    for (const [tag, popup] of open) {
      if (tag === 'many' ? data.notifications.length : data.notifications.some((n) => n.id === tag)) continue
      popup.close()
      open.delete(tag)
    }
    if (quietly || !news.length || (await navigator.locks.query()).held?.some((lock) => lock.name === visible)) return
    if (news.length > 3) show('many', i18n.global.t('email.several', { count: news.length }, news.length), '/notifications')
    else for (const n of news.reverse()) show(n.id, noticeText(n), noticeLink(n))
  })
}

/** Lets the other tabs know whether this one can be seen. A lock also ends if the tab crashes. */
export function sayVisible() {
  if (!navigator.locks) return
  let hide: (() => void) | undefined
  const say = () => {
    hide?.()
    hide = undefined
    if (!document.hidden) void navigator.locks.request(visible, { mode: 'shared' }, () => new Promise<void>((done) => (hide = done)))
  }
  document.addEventListener('visibilitychange', say)
  say()
}
