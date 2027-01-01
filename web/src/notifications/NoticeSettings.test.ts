import { expect, it, vi } from 'vitest'
import { createApp } from 'vue'
import { api } from '../api/client'
import { i18n } from '../i18n'
import * as connection from '../live/connection'
import NoticeSettings from './NoticeSettings.vue'

it('removes the flood choice when the administrator loses the role with settings open', async () => {
  const get = vi.fn().mockResolvedValueOnce({ data: { choices: { message: 'all', flood: 'off' } } })
    .mockResolvedValueOnce({ data: { choices: { message: 'all' } } })
  vi.spyOn(api, 'GET').mockImplementation(get)
  const listen = vi.spyOn(connection, 'listen')
  const root = document.createElement('div')
  const app = createApp(NoticeSettings).use(i18n)
  vi.useFakeTimers()
  try {
    app.mount(root)
    await vi.advanceTimersByTimeAsync(0)
    expect(root.textContent).toContain('Unusually many new chats from the widget')
    listen.mock.calls[0]?.[0]({ kind: 'notification', id: '2' })
    await vi.advanceTimersByTimeAsync(3000)
    expect(root.textContent).not.toContain('Unusually many new chats from the widget')
    expect(root.textContent).toContain('A customer writes in my conversation')
  } finally {
    app.unmount()
    vi.useRealTimers()
    vi.restoreAllMocks()
  }
})
