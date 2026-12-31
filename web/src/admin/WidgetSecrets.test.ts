import { expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import { api } from '../api/client'
import { i18n } from '../i18n'
import WidgetSecrets from './WidgetSecrets.vue'

it('ignores an older list that still has a deleted secret', async () => {
  let finish!: (value: unknown) => void
  const older = new Promise(resolve => { finish = resolve })
  const get = vi.fn().mockRejectedValueOnce(new Error())
    .mockReturnValueOnce(older)
    .mockResolvedValueOnce({ data: { secrets: [] } })
  vi.spyOn(api, 'GET').mockImplementation(get)
  const root = document.createElement('div')
  const app = createApp(WidgetSecrets).use(i18n)
  app.component('RouterLink', {})
  try {
    app.mount(root)
    await vi.waitFor(() => expect(root.textContent).toContain('Try again'))
    const retry = root.querySelectorAll('button')[1]!
    retry.click()
    retry.click()
    await vi.waitFor(() => expect(root.querySelector('button')!.disabled).toBe(false))
    finish({ data: { secrets: [{ id: '1', createdAt: '2026-01-01' }] } })
    await older
    await nextTick()
    await nextTick()
    expect(root.querySelector('li')).toBeNull()
  } finally {
    app.unmount()
    vi.restoreAllMocks()
  }
})
