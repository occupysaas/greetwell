import { expect, test, type Page } from '@playwright/test'
import { add, checkPage, open, unique } from './helpers'

/** A conversation with a word that is in no other. */
async function begin(page: Page, body: string) {
  const word = `x${unique()}`
  const contact = await add(page, '/contacts', { external_id: unique(), name: `Rosa ${unique()}` })
  const reply = await page.request.post('/conversations', { data: { from: { type: 'user', id: contact }, body: body.replace('WORD', word) } })
  expect(reply.ok(), await reply.text()).toBe(true)
  return { word, contact, id: (await reply.json()).conversation_id as string }
}
async function send(page: Page, id: string, data: object, what = 'reply') {
  const reply = await page.request.post(`/conversations/${id}/${what}`, { data })
  expect(reply.ok(), await reply.text()).toBe(true)
}
const field = (page: Page) => page.getByRole('searchbox', { name: 'Search conversations' })
const rows = (page: Page) => page.locator('main li:has([data-conversation])')

test('finds a closed conversation of a colleague with only the keyboard', async ({ page }) => {
  const { word, contact, id } = await begin(page, 'The WORD is broken')
  for (let i = 0; i < 15; i++) await send(page, id, { message_type: 'comment', type: 'user', intercom_user_id: contact, body: `Message ${i}<br>and<br>more<br>lines` })
  await send(page, id, { message_type: 'close', type: 'admin', admin_id: '1' }, 'parts')
  await open(page, '/app/inbox')
  await expect(page.getByRole('tab', { name: 'Open' })).toBeVisible()
  await page.keyboard.press('/')
  await expect(field(page)).toBeFocused()
  await page.keyboard.type(word.slice(0, 7).toUpperCase())
  await expect(rows(page)).toHaveCount(1)
  await expect(page.locator('mark')).toHaveText(word)
  await expect(rows(page)).toContainText('Closed')
  await page.keyboard.press('Enter')
  await expect(page.locator('[data-conversation]')).toBeFocused()
  await page.keyboard.press('Enter')
  // It begins at the message that was found, not at the newest.
  await expect(page.locator('[data-shown]')).toContainText(word)
  await expect(page.locator('[data-shown]')).toBeInViewport()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(field(page)).toHaveValue(word.slice(0, 7).toUpperCase())
  await field(page).fill('')
  await expect(page.getByRole('tab', { name: 'Open' })).toBeVisible()
  await expect.poll(() => new URL(page.url()).search).toBe('')
})

test('one step back leaves the search', async ({ page }) => {
  const { word } = await begin(page, 'WORD')
  await open(page, '/app/inbox?assignee=none')
  await field(page).pressSequentially(word, { delay: 60 })
  await expect(rows(page)).toHaveCount(1)
  await page.reload()
  await expect(field(page)).toHaveValue(word)
  await expect(rows(page)).toHaveCount(1)
  await page.goBack()
  await expect(field(page)).toHaveValue('')
  await expect.poll(() => new URL(page.url()).search).toBe('?assignee=none')
})

test('narrows down, and says why nothing is there', async ({ page }) => {
  const { word, id } = await begin(page, 'WORD')
  await send(page, id, { message_type: 'note', type: 'admin', admin_id: '1', body: `Secret about ${word}` })
  await open(page, `/app/inbox?q=${word}`)
  await expect(page.locator('[data-found]')).toHaveText(`Note: Secret about ${word}`)
  await page.getByRole('button', { name: 'Narrow down' }).click()
  await page.getByRole('search').getByLabel('State').selectOption('Closed')
  await expect(page.getByText('Nothing found')).toBeVisible()
  await page.getByRole('search').getByLabel('State').selectOption('Any state')
  await expect(rows(page)).toHaveCount(1)
  await page.getByLabel('Last message until').fill('2020-01-01')
  await expect(page.getByText('Nothing found')).toBeVisible()
  await checkPage(page)
  await page.getByLabel('Last message until').fill('')
  await page.getByLabel('Last message from').fill('2020-01-01')
  await expect(rows(page)).toHaveCount(1)
  await field(page).fill('&!')
  await expect(page.getByText('Use 1 to 10 words with letters or numbers.')).toBeVisible()
})

test('a message can’t become part of the page', async ({ page }) => {
  const { word } = await begin(page, 'WORD &lt;img src=x onerror=&quot;document.title=1&quot;&gt; &lt;/mark&gt;')
  await open(page, `/app/inbox?q=${word}`)
  await expect(page.locator('[data-found]')).toHaveText(`${word} <img src=x onerror="document.title=1"> </mark>`)
  await expect(page.locator('main img')).toHaveCount(0)
  await expect(page).not.toHaveTitle('1')
})

for (const [locale, theme] of [['en', 'dark'], ['de', 'light'], ['he', 'light'], ['he', 'dark']] as const) {
  test(`searching in ${locale}, ${theme}`, async ({ page }) => {
    const { word, id } = await begin(page, `${'Many words come before it. '.repeat(8)} WORD ${'and after it '.repeat(30)}`)
    await open(page, `/app/inbox?q=${word}&state=open`, locale, theme)
    await page.locator('mark').waitFor()
    await checkPage(page)
    if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/search-${locale}-${theme}-${test.info().project.name}.png` })
    await page.locator('[data-conversation]').click()
    await page.locator('[data-shown]').waitFor()
    await checkPage(page)
    expect(new URL(page.url()).searchParams.get('conversation')).toBe(id)
  })
}
