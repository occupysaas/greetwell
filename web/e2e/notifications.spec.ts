import { expect, test, type Page } from '@playwright/test'
import { add, checkPage, colleague, open, unique } from './helpers'

/** Begins a conversation and gives it to someone. */
async function give(page: Page, to: string, name = `Rosa ${unique()}`) {
  const contact = await add(page, '/contacts', { external_id: unique(), name })
  const { conversation_id: id } = (await (await page.request.post('/conversations', { data: { from: { type: 'user', id: contact }, body: 'SECRET' } })).json()) as { conversation_id: string }
  const me = await number(page)
  const reply = await page.request.post(`/conversations/${id}/parts`, { data: { message_type: 'assignment', type: 'admin', admin_id: me, assignee_id: to } })
  expect(reply.ok(), await reply.text()).toBe(true)
  const write = async () => expect((await page.request.post(`/conversations/${id}/reply`, { data: { message_type: 'comment', type: 'user', intercom_user_id: contact, body: 'SECRET' } })).ok()).toBe(true)
  return { id, name, write }
}
const number = async (page: Page) => ((await (await page.request.get('/me')).json()) as { id: string }).id

test('the bell counts by itself, and opening a conversation clears it', async ({ page, browser, baseURL }) => {
  const mei = await colleague(browser, baseURL!)
  const to = await number(mei)
  await open(mei, '/app/')
  await expect(mei.getByRole('link', { name: 'Notifications', exact: true })).toBeVisible()
  const { name, write } = await give(page, to)
  await expect(mei.getByRole('link', { name: 'Notifications, 1 unread' })).toBeVisible()
  await expect(mei).toHaveTitle('(1) Home · Greetwell')
  await checkPage(mei)

  // With only the keyboard.
  await mei.getByRole('link', { name: 'Notifications, 1 unread' }).press('Enter')
  const row = mei.getByRole('tabpanel').getByRole('listitem')
  await expect(row).toHaveText(new RegExp(`Ada Bello gave you the conversation with ${name}`))
  await write()
  await write()
  await expect(row.first()).toContainText(`${name} wrote to you 2 times`)
  await expect(row).toHaveCount(2)
  await checkPage(mei)
  await row.first().getByRole('button', { name: /^Mark as read/ }).press('Enter')
  await expect(row).toHaveCount(1)
  await expect(mei).toHaveTitle('(1) Notifications · Greetwell')
  await mei.getByRole('tab', { name: 'All' }).click()
  await expect(row).toHaveCount(2)
  await checkPage(mei)
  await row.last().getByRole('link').press('Enter')
  await expect(mei.getByRole('dialog').locator('[data-part=source]')).toBeVisible()
  await expect(mei).toHaveTitle('Inbox · Greetwell')

  await give(page, to)
  await expect(mei).toHaveTitle('(1) Inbox · Greetwell')
  await mei.goto('/app/notifications')
  await mei.getByRole('button', { name: 'Mark all as read' }).click()
  await expect(mei.getByText('No notifications')).toBeVisible()
  await expect(mei).toHaveTitle('Notifications · Greetwell')
  await checkPage(mei)
  await mei.context().close()
})

test('the header fits on the narrowest phones', async ({ page }) => {
  for (const width of [390, 360, 320]) {
    await page.setViewportSize({ width, height: 700 })
    await open(page, '/app/notifications')
    await expect(page.getByRole('link', { name: 'Notifications', exact: true })).toBeVisible()
    await checkPage(page)
  }
})

/** Records the pop-ups of the browser, and lets a page seem hidden. */
const pretend = (page: Page) => page.addInitScript(() => {
  const shown: { text: string; click: () => void }[] = []
  let hidden = false
  class Fake {
    static permission = 'default'
    static requestPermission = () => Promise.resolve((Fake.permission = 'granted'))
    onclick?: () => void
    constructor(text: string) {
      shown.push({ text, click: () => this.onclick?.() })
    }
    close() {}
  }
  if (localStorage.getItem('greetwell.popups') === 'on') Fake.permission = 'granted'
  Object.defineProperty(document, 'hidden', { get: () => hidden })
  Object.assign(window, { Notification: Fake, shown, hide: (yes: boolean) => {
    hidden = yes
    document.dispatchEvent(new Event('visibilitychange'))
  } })
})
type Pretending = { shown: { text: string; click: () => void }[]; hide: (yes: boolean) => void }
const shown = (page: Page) => page.evaluate(() => (window as unknown as Pretending).shown.map((n) => n.text))
const hide = (page: Page, yes: boolean) => page.evaluate((y) => (window as unknown as Pretending).hide(y), yes)

test('a pop-up shows once, and only while nobody sees Greetwell', async ({ page, browser, baseURL }) => {
  const mei = await colleague(browser, baseURL!)
  const phone = (mei.viewportSize()?.width ?? 0) < 1024
  const to = await number(mei)
  await pretend(mei)
  await give(page, to)
  await open(mei, '/app/account')
  if (phone && (await mei.evaluate(() => /Android/.test(navigator.userAgent)))) {
    await expect(mei.getByText('This browser can’t show them here.')).toBeVisible()
    await mei.context().close()
    return
  }
  await mei.getByRole('button', { name: 'Turn on in this browser' }).click()
  await expect(mei.getByRole('button', { name: 'Turn off in this browser' })).toBeVisible()
  const other = await mei.context().newPage()
  await pretend(other)
  await open(other, '/app/')
  await expect(other).toHaveTitle('(1) Home · Greetwell')

  // One of the two can be seen.
  await hide(mei, true)
  await give(page, to)
  await expect(mei).toHaveTitle(/^\(2\)/)
  await expect(other).toHaveTitle(/^\(2\)/)
  await hide(other, true)
  const { id, name } = await give(page, to)
  const both = async () => [...(await shown(mei)), ...(await shown(other))]
  await expect.poll(both).toEqual([`Ada Bello gave you the conversation with ${name}`])
  await expect(mei).toHaveTitle(/^\(3\)/)
  await expect(other).toHaveTitle(/^\(3\)/)
  expect(await both()).toHaveLength(1)

  const showing = (await shown(mei)).length ? mei : other
  await hide(showing, false)
  await showing.evaluate(() => (window as unknown as Pretending).shown[0]!.click())
  await expect(showing).toHaveURL(new RegExp(`conversation=${id}`))
  await expect(showing.getByRole('dialog').locator('[data-part=source]')).toBeVisible()
  await mei.context().close()
})

test('everyone chooses what they hear about', async ({ page, browser, baseURL }) => {
  const mei = await colleague(browser, baseURL!)
  const to = await number(mei)
  await open(mei, '/app/account')
  await expect(mei.getByText('This server sends no email.')).toBeVisible()
  const saved = mei.waitForResponse((r) => r.url().endsWith('/notification-settings') && r.request().method() === 'PUT' && !!r.request().postDataJSON().choices)
  await mei.getByLabel('I get a conversation').selectOption('Off')
  expect((await saved).ok()).toBe(true)
  const { write } = await give(page, to)
  await write()
  await expect(mei).toHaveTitle('(1) Your account · Greetwell')
  await mei.reload()
  await expect(mei.getByLabel('I get a conversation')).toHaveValue('off')

  // What the server refuses goes back.
  await mei.route('**/notification-settings', (route) => (route.request().method() === 'PUT' ? route.fulfill({ status: 500, json: {} }) : route.continue()))
  await mei.getByLabel('A colleague mentions me').selectOption('Off')
  await expect(mei.getByRole('alert').filter({ hasText: /\w/ })).toBeVisible()
  await expect(mei.getByLabel('A colleague mentions me')).toHaveValue('all')
  await mei.context().close()
})

test('emails are in the language that was chosen last', async ({ browser, baseURL }) => {
  const mei = await colleague(browser, baseURL!)
  const language = async () => ((await (await mei.request.get('/api/greetwell/1/notification-settings')).json()) as { language: string }).language
  await open(mei, '/app/')
  await expect.poll(language).toBe('en')
  await mei.getByRole('button', { name: 'Language' }).click()
  await mei.getByRole('menuitemradio', { name: 'Deutsch' }).click()
  await expect.poll(language).toBe('de')
  await mei.context().close()
})

for (const [locale, theme] of [['en', 'dark'], ['he', 'light']] as const) {
  test(`notifications in ${locale}, ${theme}`, async ({ page, browser, baseURL }) => {
    const mei = await colleague(browser, baseURL!)
    const { write } = await give(page, await number(mei))
    await write()
    await open(mei, '/app/notifications', locale, theme)
    await expect(mei.locator('[data-notice]:visible')).toHaveCount(2)
    await checkPage(mei)
    if (process.env.SHOTS) await mei.screenshot({ path: `${process.env.SHOTS}/notices-${locale}-${test.info().project.name}.png` })
    await mei.goto('/app/account')
    await expect(mei.locator('main select')).toHaveCount(5)
    await checkPage(mei)
    if (process.env.SHOTS) await mei.screenshot({ fullPage: true, path: `${process.env.SHOTS}/settings-${locale}-${test.info().project.name}.png` })
    await mei.context().close()
  })
}
