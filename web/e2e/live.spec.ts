import { execFileSync } from 'node:child_process'
import { expect, test, type Browser, type Page } from '@playwright/test'
import { checkPage, open } from './helpers'
import { password } from './setup'

const unique = () => Math.random().toString(36).slice(2, 10)
/** A colleague with a browser of their own. */
async function colleague(browser: Browser, baseURL: string) {
  const email = `mei-${unique()}@example.com`
  execFileSync('../greetwell', ['add-user', '-email', email, '-name', 'Mei Tanaka'], { input: password })
  const context = await browser.newContext({ baseURL, storageState: { cookies: [], origins: [] } })
  expect((await context.request.post('/api/greetwell/1/session', { data: { email, password } })).ok()).toBe(true)
  return context.newPage()
}
async function add(page: Page, path: string, data: object) {
  const reply = await page.request.post(path, { data })
  expect(reply.ok(), await reply.text()).toBe(true)
  return (await reply.json()).id as string
}
/** Fails if the page is loaded again. */
const mark = (page: Page) => page.evaluate(() => void ((window as { same?: boolean }).same = true))
const unchanged = (page: Page) => page.evaluate(() => (window as { same?: boolean }).same)

test('what a colleague does shows up, and so does the colleague', async ({ page, browser, baseURL }) => {
  const mei = await colleague(browser, baseURL!)
  const word = unique()
  await open(page, '/app/contacts')
  await page.getByLabel('Search by name').fill(word)
  await expect(page.getByText('Nothing matches your search.')).toBeVisible()
  await mark(page)
  const id = await add(mei, '/contacts', { external_id: word, name: `Rosa ${word}` })
  await page.getByRole('link', { name: `Rosa ${word}` }).click()

  const profile = page.getByRole('dialog', { name: `Rosa ${word}` })
  await profile.getByLabel('New note').fill('Half a sent')
  await open(mei, `/app/contacts?contact=${id}`)
  await expect(mei.getByText('Ada Bello is writing')).toBeVisible()
  await expect(profile.getByText('Mei Tanaka is here too')).toBeVisible()
  await checkPage(page)
  await mei.getByLabel('New note').fill('From Mei')
  await expect(profile.getByText('Mei Tanaka is writing')).toBeVisible()
  await mei.getByRole('button', { name: 'Add note' }).click()
  await expect(profile.getByText('From Mei')).toBeVisible()
  await expect(profile.getByLabel('New note')).toHaveValue('Half a sent')
  await expect(profile.getByLabel('New note')).toBeFocused()
  await mei.getByRole('dialog').getByRole('button', { name: 'Close' }).click()
  await expect(profile.getByText('Mei Tanaka is')).toHaveCount(0)
  expect(await unchanged(page)).toBe(true)
  await mei.context().close()
})

test('tabs share a connection, and another one takes over', async ({ page, context }) => {
  const streams = new Set<Page>()
  context.on('request', (request) => request.url().endsWith('/live') && streams.add(request.frame().page()))
  const word = unique()
  await open(page, '/app/contacts')
  await expect.poll(() => streams.size).toBe(1)
  const second = await context.newPage()
  await open(second, '/app/contacts')
  await second.getByLabel('Search by name').fill(word)
  await expect(second.getByText('Nothing matches your search.')).toBeVisible()
  await add(page, '/contacts', { external_id: `${word}-1`, name: `First ${word}` })
  await expect(second.getByText(`First ${word}`)).toBeVisible()
  expect(streams.has(second)).toBe(false)
  await page.close()
  await expect.poll(() => streams.has(second)).toBe(true)
  await add(second, '/contacts', { external_id: `${word}-2`, name: `Second ${word}` })
  await expect(second.getByText(`Second ${word}`)).toBeVisible()
})
