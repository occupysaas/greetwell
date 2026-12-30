import { onScopeDispose, ref, watch } from 'vue'

const name = 'greetwell.keys'
/** Keys of one letter get in the way of speech control, so they can be turned off. */
export const keysOn = ref(localStorage.getItem(name) !== 'off')
watch(keysOn, (on) => localStorage.setItem(name, on ? 'on' : 'off'))

/** The letter on the key, also with a Hebrew or Cyrillic keyboard. */
const letter = (event: KeyboardEvent) => (/^[a-z?/]$/i.test(event.key) ? event.key : /^Key[A-Z]$/.test(event.code) ? event.code[3]! : '').toLowerCase()

/** Does something for single keys, while nobody types and exactly `dialogs` are open. */
export function useKeys(dialogs: number, keys: Record<string, () => unknown>) {
  function press(event: KeyboardEvent) {
    if (!keysOn.value || event.defaultPrevented || event.isComposing || event.repeat || event.ctrlKey || event.metaKey || event.altKey) return
    if ((event.target as Element).closest?.('input:not([type=checkbox]), textarea, select, [role=menu]')) return
    const act = keys[letter(event)]
    if (!act || document.querySelectorAll('dialog[open]').length !== dialogs) return
    event.preventDefault()
    void act()
  }
  document.addEventListener('keydown', press)
  onScopeDispose(() => document.removeEventListener('keydown', press))
}
