import { onScopeDispose } from 'vue'
import { listen, type Change } from './connection'

const pause = 2000

/** Calls `then` soon after something changed that `wanted` accepts, and after a lost
 * connection. It isn't called more than every two seconds, and in a hidden tab only once
 * that is shown again. */
export function useLive(wanted: (change: Change) => boolean, then: () => unknown) {
  let timer: ReturnType<typeof setTimeout> | undefined
  let due = false
  let last = 0
  function plan() {
    if (!due || timer !== undefined || document.hidden) return
    // Not everyone who sees the same list should ask in the same moment.
    const wait = Math.max(0, last + pause - Date.now()) + Math.random() * 300
    timer = setTimeout(() => {
      timer = undefined
      due = false
      last = Date.now()
      void then()
    }, wait)
  }
  const forget = listen((change) => {
    if (change.kind !== 'resync' && !wanted(change)) return
    due = true
    plan()
  })
  document.addEventListener('visibilitychange', plan)
  onScopeDispose(() => {
    forget()
    clearTimeout(timer)
    document.removeEventListener('visibilitychange', plan)
  })
}
