import { onScopeDispose, ref, watch, type Ref } from 'vue'

/** Follows a text once nobody has typed for a moment. */
export function useDelayed(text: Ref<string>) {
  const settled = ref(text.value.trim())
  let timer: ReturnType<typeof setTimeout> | undefined
  watch(text, (typed) => {
    clearTimeout(timer)
    timer = setTimeout(() => (settled.value = typed.trim()), 250)
  })
  onScopeDispose(() => clearTimeout(timer))
  return settled
}
