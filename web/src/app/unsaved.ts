import { onScopeDispose } from 'vue'

const checks = new Set<() => boolean>()

/** Asks before the page is left while `check` says there are unsaved changes. */
export function useUnsaved(check: () => boolean) {
  checks.add(check)
  onScopeDispose(() => checks.delete(check))
}
let settled = false
/** For a change of page after someone has already agreed to lose the changes. */
export async function withoutAsking(go: () => Promise<unknown>) {
  settled = true
  await go().finally(() => (settled = false))
}
export const hasUnsaved = () => !settled && [...checks].some((check) => check())
