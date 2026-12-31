// Roving tabindex keyboard navigation for the rich-text editor toolbar.
// Adapted from occupysaas/sophidora web/src/richtext/toolbar.ts (commit 5d10fd8fdd514fe9d8769a08bf2c52fdb221ac44, Apache-2.0).
import { computed, ref, type Ref } from 'vue'

/** A toolbar is one stop for Tab. The arrow keys move inside it. */
export function useToolbar(tools: Ref<{ disabled?: boolean }[]>) {
  const current = ref(0)
  function move(event: KeyboardEvent) {
    const buttons = [...(event.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>('button')]
    if (buttons.length === 0) return
    const forward = document.documentElement.dir === 'rtl' ? 'ArrowLeft' : 'ArrowRight'
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return
    event.preventDefault()
    const step = event.key === forward ? 1 : buttons.length - 1
    let to = current.value
    do to = (to + step) % buttons.length
    while (buttons[to]?.disabled && to !== current.value)
    current.value = to
    buttons[to]?.focus()
  }
  const stop = computed(() => (tools.value[current.value]?.disabled ? tools.value.findIndex((tool) => !tool.disabled) : current.value))
  return { current, stop, move }
}
