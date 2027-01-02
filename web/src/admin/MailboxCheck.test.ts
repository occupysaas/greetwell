import { afterEach, expect, it, vi } from 'vitest'
import { createApp, nextTick, type App } from 'vue'
import type { Schemas } from '../api/client'
import { showTime } from '../contacts/text'
import { i18n, loadLanguage } from '../i18n'
import EmailPage from './EmailPage.vue'

const root = document.createElement('div')
let app: App | undefined
afterEach(() => {
  app?.unmount()
  root.remove()
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  i18n.global.locale.value = 'en'
})

function ready(): Schemas['MailboxCheck'] {
  return {
    started_at: Math.floor(Date.now() / 1000), result: 'ready',
    letter: { state: 'arrived', reason: '', detail: '' },
    signature: { state: 'ok', domain: 'example.com', detail: '' },
    spf: { state: 'ok', name: 'example.com', found: 'v=spf1 -all' },
    dmarc: { state: 'ok', name: '_dmarc.example.com', found: 'v=DMARC1; p=none', policy: 'none' },
    mx: { state: 'ok', name: 'reply.example.com', found: '10 mail.example.com' },
  }
}

function waiting() {
  const check = ready()
  check.result = 'waiting'
  check.letter.state = 'waiting'
  check.signature.state = 'pending'
  return check
}

const button = (label: string) => [...root.querySelectorAll('button')].find(b => (b.getAttribute('aria-label') || b.textContent) === label)!
const tick = (ms = 0) => vi.advanceTimersByTimeAsync(ms)

async function page(check: unknown) {
  vi.useFakeTimers()
  const mailbox = { id: '7', name: 'Help', address: 'help@example.com', enabled: true, handoff_delay_seconds: 120, check }
  const fetch = vi.fn(async (_request: Request) => Response.json({ mailboxes: [mailbox] }))
  vi.stubGlobal('fetch', fetch)
  document.body.append(root)
  app = createApp(EmailPage).use(i18n)
  app.component('RouterLink', {})
  app.mount(root)
  await tick()
  return { fetch, mailbox }
}

it('shows the next step when a new mailbox is saved', async () => {
  const { fetch, mailbox } = await page(null)
  expect(root.textContent).toContain('Not checked yet')
  expect(button('Details: Help').disabled).toBe(true)
  button('Add a mailbox').click()
  await nextTick()
  await tick()
  const form = root.querySelector('dialog[open] form')!
  const inputs = form.querySelectorAll('input')
  for (const [index, value] of ['Help', 'help@example.com'].entries()) {
    inputs[index]!.value = value
    inputs[index]!.dispatchEvent(new Event('input'))
  }
  fetch.mockResolvedValueOnce(Response.json({ ...mailbox, ingest_token: 'example' }))
  form.dispatchEvent(new Event('submit', { cancelable: true }))
  await tick()
  expect(root.querySelector('[data-ingest-token]')?.textContent).toContain('Once incoming mail is set up')
})

it.each([
  ['letter', 'waiting', 'Waiting', 'on its way'],
  ['letter', 'arrived', 'OK', 'came back'],
  ['letter', 'lost', 'Problem', '15 minutes'],
  ['letter', 'refused', 'Problem', 'refused'],
  ['signature', 'pending', 'Not checked', 'need the test email'],
  ['signature', 'ok', 'OK', 'signed by your domain'],
  ['signature', 'other_domain', 'Problem', 'different domain'],
  ['signature', 'missing', 'Problem', 'address elsewhere'],
  ['signature', 'invalid', 'Problem', 'changed on the way'],
  ['signature', 'unknown', 'Not checked', 'verify the signature'],
  ['spf', 'ok', 'OK', 'one list'],
  ['spf', 'missing', 'Advice', 'no list'],
  ['spf', 'several', 'Problem', 'several lists'],
  ['spf', 'anyone', 'Problem', 'anyone'],
  ['dmarc', 'ok', 'OK', 'one rule'],
  ['dmarc', 'missing', 'Advice', 'no rule'],
  ['dmarc', 'several', 'Problem', 'several rules'],
  ['mx', 'ok', 'OK', 'where to send replies'],
  ['mx', 'missing', 'Problem', 'nowhere to send replies'],
  ['mx', 'address_only', 'Advice', 'network address'],
  ['mx', 'refuses_mail', 'Problem', 'accepts no mail'],
  ...['spf', 'dmarc', 'mx'].flatMap(key => [
    [key, 'pending', 'Checking', 'looking up'],
    [key, 'unknown', 'Not checked', 'couldn’t check'],
  ]),
] as [string, string, string, string][])('%s %s has a state and guidance', async (key, state, word, sentence) => {
  const check = ready()
  Object.assign(check[key as keyof typeof check], { state })
  await page(check)
  button('Details: Help').click()
  await nextTick()
  const rows = root.querySelectorAll('[data-mailbox] li')
  expect(rows).toHaveLength(5)
  const row = rows[['letter', 'signature', 'spf', 'dmarc', 'mx'].indexOf(key)]!
  expect(row.textContent).toContain(word)
  expect(row.textContent).toContain(sentence)
  if (key === 'spf') expect(row.textContent).toContain('Greetwell can’t tell')
})

it.each([['no_server', 'Set up a mail server'], ['disabled', 'Enable this mailbox'], ['failed', 'busy'], ['future', 'couldn’t send']])('explains %s', async (reason, sentence) => {
  await page({ ...ready(), result: 'incomplete', letter: { state: 'not_sent', reason, detail: '<b>later</b>' } })
  button('Details: Help').click()
  await nextTick()
  expect(root.textContent).toContain('Not fully checked')
  expect(root.textContent).toContain('Not sent')
  expect(root.textContent).toContain(sentence)
  expect(root.textContent).toContain('<b>later</b>')
  expect(root.querySelector('b')).toBeNull()
})

it.each(['reject', 'quarantine', 'none'])('warns about an unsigned reply under %s', async policy => {
  const check = ready()
  check.result = 'attention'
  check.signature.state = 'missing'
  check.dmarc.policy = policy
  await page(check)
  button('Details: Help').click()
  await nextTick()
  expect(root.textContent).toContain('Needs attention')
  expect(root.textContent).toContain('deliver to themselves')
  expect(root.textContent?.includes('refused or go to spam')).toBe(policy !== 'none')
})

it('shows record names and values and copies the starter rule', async () => {
  const check = ready()
  check.dmarc.state = 'missing'
  check.dmarc.found = ''
  const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
  await page(check)
  button('Details: Help').click()
  await nextTick()
  for (const value of ['_dmarc.example.com', 'v=spf1 -all', 'reply.example.com', '10 mail.example.com', 'v=DMARC1; p=none']) expect(root.textContent).toContain(value)
  button('Copy record').click()
  expect(copy).toHaveBeenCalledWith('v=DMARC1; p=none')
})

it('keeps long records isolated and wrappable in Hebrew even with future codes', async () => {
  await loadLanguage('he')
  i18n.global.locale.value = 'he'
  const found = '<b>' + 'a'.repeat(497)
  await page({ ...ready(), result: 'future', spf: { state: 'future', name: 'example.com', found } })
  root.querySelector<HTMLButtonElement>('[aria-expanded=false]')!.click()
  await nextTick()
  const record = [...root.querySelectorAll('[dir=ltr]')].find(el => el.textContent === found)!
  expect(record.closest('.wrap-anywhere')).toBeTruthy()
  expect(record.querySelector('b')).toBeNull()
  expect(root.textContent).not.toContain('mailCheck.')
})

it('checks by id, keeps focus and announces the new result once, then stops', async () => {
  const { fetch, mailbox } = await page(null)
  const start = button('Check: Help')
  start.focus()
  const check = waiting()
  fetch.mockResolvedValueOnce(Response.json({ ...mailbox, check }))
  start.click()
  await tick()
  expect(fetch.mock.calls[1]![0].method).toBe('POST')
  expect(fetch.mock.calls[1]![0].url).toMatch(/mailboxes\/7\/check$/)
  expect(root.textContent).toContain('Waiting for the test email')
  expect(root.textContent).toContain(showTime(check.started_at))
  expect(document.activeElement).toBe(start)
  const details = button('Details: Help')
  details.click()
  details.focus()
  const status = root.querySelector('[data-mailbox] [role=status]')!
  const announcements: string[] = []
  const observer = new MutationObserver(() => announcements.push(status.textContent!))
  observer.observe(status, { childList: true, subtree: true, characterData: true })
  mailbox.check = check
  await tick(4999)
  expect(fetch).toHaveBeenCalledTimes(2)
  await tick(1)
  expect(fetch).toHaveBeenCalledTimes(3)
  mailbox.check = { ...ready(), started_at: check.started_at }
  await tick(5000)
  expect(root.querySelector('[data-mailbox] [role=status]')?.textContent).toContain('Ready')
  expect(document.activeElement).toBe(details)
  expect(details.getAttribute('aria-expanded')).toBe('true')
  await tick(10000)
  observer.disconnect()
  expect(announcements).toEqual([expect.stringContaining('Ready')])
  expect(fetch).toHaveBeenCalledTimes(4)
})

it('skips hidden tabs and stops when the server finishes', async () => {
  const check = waiting()
  check.result = 'attention'
  check.started_at -= 885
  const { fetch } = await page(check)
  const hidden = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
  await tick(5000)
  expect(fetch).toHaveBeenCalledTimes(1)
  hidden.mockReturnValue('visible')
  fetch.mockRejectedValueOnce(new Error())
  await tick(5000)
  expect(fetch).toHaveBeenCalledTimes(2)
  expect(root.textContent).toContain('Needs attention')
  fetch.mockResolvedValueOnce(Response.json({ mailboxes: [] }))
  await tick(20000)
  expect(fetch).toHaveBeenCalledTimes(3)
})

it('stops on leaving even if records are pending after arrival', async () => {
  const check = ready()
  check.spf.state = 'pending'
  const { fetch } = await page(check)
  await tick(5000)
  expect(fetch).toHaveBeenCalledTimes(2)
  app!.unmount()
  app = undefined
  await tick(5000)
  expect(fetch).toHaveBeenCalledTimes(2)
})

it.each([429, 500])('keeps the result on %i', async status => {
  const { fetch } = await page(ready())
  fetch.mockResolvedValueOnce(Response.json({}, { status }))
  button('Check: Help').click()
  await tick()
  expect(root.textContent).toContain('Ready')
  expect(root.querySelector('[data-mailbox] [role=alert]')?.textContent).toContain(status === 429 ? 'Wait a minute' : 'try again')
})

it.each(['invalid', 'other_domain', 'ok', 'unknown', 'pending'] as const)('checks the evidence before warning about %s signatures', async state => {
  const check = ready()
  check.dmarc.policy = 'reject'
  check.signature.state = state
  check.signature.detail = '<b>signature</b>'
  await page(check)
  button('Details: Help').click()
  await nextTick()
  expect(root.textContent?.includes('refused or go to spam')).toBe(state === 'invalid' || state === 'other_domain')
  expect(root.textContent).toContain('<b>signature</b>')
  expect(root.querySelector('b')).toBeNull()
})

it('leaves the whole rule available when clipboard access fails', async () => {
  const check = ready()
  check.dmarc.state = 'missing'
  check.dmarc.found = ''
  vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(new Error())
  await page(check)
  button('Details: Help').click()
  await nextTick()
  button('Copy record').click()
  await tick()
  expect(root.textContent).toContain('copy it manually')
  expect(root.querySelector('[data-mailbox] code')?.textContent).toBe('v=DMARC1; p=none')
})

it('reads immediately on return after a hidden deadline and removes the listener on leaving', async () => {
  const check = waiting()
  check.started_at -= 898
  const { fetch } = await page(check)
  const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
  await tick(10000)
  visibility.mockReturnValue('visible')
  document.dispatchEvent(new Event('visibilitychange'))
  await tick()
  expect(fetch).toHaveBeenCalledTimes(2)
  app!.unmount()
  app = undefined
  document.dispatchEvent(new Event('visibilitychange'))
  await tick(5000)
  expect(fetch).toHaveBeenCalledTimes(2)
})

it('retries a final failure with a fast client clock, then gives up', async () => {
  const check = waiting()
  check.started_at -= 1000
  const { fetch } = await page(check)
  fetch.mockRejectedValue(new Error())
  await tick(60000)
  const calls = fetch.mock.calls.length
  expect(calls).toBeGreaterThan(2)
  await tick(60000)
  expect(fetch).toHaveBeenCalledTimes(calls)
})

it('reads again when a previous read covered the deadline', async () => {
  const check = waiting()
  check.started_at -= 892
  const { fetch, mailbox } = await page(check)
  let resolve!: (response: Response) => void
  fetch.mockReturnValueOnce(new Promise<Response>(done => { resolve = done }))
  await tick(10000)
  resolve(Response.json({ mailboxes: [mailbox] }))
  mailbox.check = ready()
  await tick(5000)
  expect(root.textContent).toContain('Ready')
})

it('reloads after a delayed check crosses a list update', async () => {
  const { fetch, mailbox } = await page(waiting())
  let resolve!: (response: Response) => void
  fetch.mockReturnValueOnce(new Promise<Response>(done => { resolve = done }))
  button('Details: Help').click()
  const start = button('Check: Help')
  start.focus()
  start.click()
  mailbox.address = 'new@example.com'
  mailbox.check = null
  await tick(5000)
  resolve(Response.json({ ...mailbox, address: 'old@example.com', check: ready() }))
  await tick()
  expect(root.textContent).toContain('new@example.com')
  expect(fetch.mock.calls[3]?.[0].method).toBe('GET')
  expect(document.activeElement).toBe(start)
})

it('keeps refreshing through an outage before the deadline', async () => {
  const { fetch, mailbox } = await page(waiting())
  for (let i = 0; i < 3; i++) fetch.mockRejectedValueOnce(new Error())
  await tick(15000)
  mailbox.check = ready()
  await tick(5000)
  expect(root.textContent).toContain('Ready')
})

it('keeps the new address when the list can’t be read again after a delayed check', async () => {
  const { fetch, mailbox } = await page(waiting())
  let resolve!: (response: Response) => void
  fetch.mockReturnValueOnce(new Promise<Response>(done => { resolve = done }))
  button('Check: Help').click()
  const old = { ...mailbox, check: ready() }
  mailbox.address = 'new@example.com'
  mailbox.check = null
  await tick(5000)
  fetch.mockRejectedValueOnce(new Error())
  resolve(Response.json(old))
  await tick()
  expect(root.textContent).toContain('new@example.com')
  expect(root.textContent).toContain('Not checked yet')
})

it('still reads the end of the wait after many visits to the tab', async () => {
  const check = waiting()
  const { fetch, mailbox } = await page(check)
  for (let i = 0; i < 10; i++) {
    document.dispatchEvent(new Event('visibilitychange'))
    await tick()
  }
  await tick(895_000)
  mailbox.check = { ...check, result: 'attention', letter: { ...check.letter, state: 'lost' } }
  await tick(5000)
  expect(root.textContent).toContain('Needs attention')
  const calls = fetch.mock.calls.length
  await tick(60_000)
  expect(fetch).toHaveBeenCalledTimes(calls)
})
