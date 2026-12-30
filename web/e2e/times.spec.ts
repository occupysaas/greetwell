import { expect, test, type Page } from '@playwright/test'
import { add, checkPage, open, unique } from './helpers'

const times = '/api/greetwell/1/response-times'
const me = async (page: Page) => ((await (await page.request.get('/me')).json()) as { id: string }).id
/** A team with targets around the clock, so that the tests don't depend on the hour. */
async function team(page: Page, name: string, targets: object) {
  const id = await add(page, '/api/greetwell/1/teams', { name, distribution: 'manual', members: [] })
  const reply = await page.request.put(`${times}/${id}`, { data: { zone: 'UTC', hours: [], holidays: [], firstReply: null, nextReply: null, closing: null, ...targets } })
  expect(reply.ok(), await reply.text()).toBe(true)
  return id
}
async function begin(page: Page, to: string, name: string) {
  const contact = await add(page, '/contacts', { external_id: unique(), name })
  const { conversation_id: id } = (await (await page.request.post('/conversations', { data: { from: { type: 'user', id: contact }, body: 'Hello' } })).json()) as { conversation_id: string }
  const reply = await page.request.post(`/conversations/${id}/parts`, { data: { message_type: 'assignment', type: 'team', admin_id: await me(page), assignee_id: to } })
  expect(reply.ok(), await reply.text()).toBe(true)
  return id
}

test('office hours and targets of a team', async ({ page }) => {
  const name = `Desk ${unique()}`
  await add(page, '/api/greetwell/1/teams', { name, distribution: 'manual', members: [] })
  await open(page, '/app/team')
  await page.getByRole('tab', { name: 'Response times' }).click()
  const row = page.getByRole('listitem').filter({ hasText: name })
  await expect(row).toContainText('Uses the standard')
  await checkPage(page)

  // With only the keyboard.
  await row.getByRole('button', { name: `Set its own: ${name}` }).press('Enter')
  const form = page.getByRole('dialog', { name: `Response times: ${name}` })
  await expect(form.getByLabel('Time for: First reply')).toBeFocused()
  await page.keyboard.type('4')
  await page.keyboard.press('Tab')
  await page.keyboard.press('Tab')
  await page.keyboard.type('x')
  await page.keyboard.press('Enter')
  await expect(form.getByText('Enter hours and minutes from 0:01 to 1000:00.')).toBeVisible()
  await expect(form.getByLabel('Time for: Closing')).toBeFocused()
  await form.getByLabel('Time for: Closing').fill('16:30')

  const zone = form.getByRole('combobox', { name: 'Time zone' })
  await zone.fill('Berlin')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Enter')
  await expect(zone).toHaveValue('Europe/Berlin')
  await expect(form.getByLabel('Monday')).toBeChecked()
  await expect(form.getByLabel('Sunday')).not.toBeChecked()
  await form.getByLabel('If a customer writes at').fill('2026-03-06T16:00')
  await expect(form.locator('[data-example]')).toContainText('First reply is due Monday, March 9 at 12:00 PM.')

  // Saturday mornings too, and no Monday.
  await form.getByRole('button', { name: 'Add hours' }).press('Enter')
  const saturday = form.getByRole('group', { name: 'Office hours 2' })
  await saturday.getByLabel('To', { exact: true }).fill('08:00')
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('Choose at least one day.')).toBeVisible()
  await expect(form.getByText('The end must be after the beginning.')).toBeVisible()
  await checkPage(page)
  await saturday.getByLabel('Saturday').check()
  await saturday.getByLabel('To', { exact: true }).fill('12:00')
  await expect(form.locator('[data-example]')).toContainText('First reply is due Saturday, March 7 at 12:00 PM.')
  await form.getByRole('button', { name: 'Add a holiday' }).click()
  await form.getByLabel('Date', { exact: true }).fill('2026-03-07')
  await form.getByLabel('Name', { exact: true }).fill('Spring party')
  await expect(form.locator('[data-example]')).toContainText('First reply is due Monday, March 9 at 12:00 PM.')
  await checkPage(page)
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form).toHaveCount(0)
  await expect(row).toContainText('Europe/Berlin · First reply 4:00 · Closing 16:30')

  await row.getByRole('button', { name: `Edit: ${name}` }).click()
  await expect(form.getByRole('group', { name: 'Office hours 2' }).getByLabel('Saturday')).toBeChecked()
  await expect(form.getByLabel('Name', { exact: true })).toHaveValue('Spring party')
  await form.getByRole('button', { name: 'Close', exact: true }).click()
  await row.getByRole('button', { name: `Remove: ${name}` }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Remove' }).click()
  await expect(row).toContainText('Uses the standard')
})

test('the inbox says what is due first', async ({ page }) => {
  const word = unique()
  const [slow, fast] = [await team(page, `Slow ${word}`, { firstReply: 600, closing: 6000 }), await team(page, `Fast ${word}`, { firstReply: 30, nextReply: 20, closing: 6000 })]
  const id = await begin(page, fast, `Fatima ${word}`)
  await begin(page, slow, `Sven ${word}`)
  await open(page, `/app/inbox?assignee=any&team=${fast}&sort=due`)
  const row = page.getByRole('listitem').filter({ hasText: `Fatima ${word}` })
  await expect(row.locator('[data-due]')).toHaveText(/^Reply due in (29|30) minutes$/)
  await expect(page.getByRole('main').getByLabel('Order').first()).toHaveValue('due')
  await checkPage(page)

  await row.getByRole('link').click()
  const talk = page.getByRole('dialog')
  const clocks = talk.locator('[data-clocks]')
  await expect(clocks).toContainText(/First reply: ?Reply due in/)
  await checkPage(page)
  expect((await page.request.post(`/conversations/${id}/reply`, { data: { message_type: 'comment', type: 'admin', admin_id: await me(page), body: 'Hi' } })).ok()).toBe(true)
  await expect(clocks).toContainText('in time')
  await expect(clocks).toContainText('paused until the customer writes')
  await page.goto(`/app/inbox?assignee=any&team=${slow}`)
  await expect(page.getByRole('listitem').filter({ hasText: `Sven ${word}` }).locator('[data-due]')).toHaveText(/^Reply due .*\d/)
})

for (const [locale, theme] of [['he', 'dark'], ['de', 'light']] as const) {
  test(`response times in ${locale}`, async ({ page }, info) => {
    const shot = async (name: string) => { if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/times-${name}-${locale}-${info.project.name}.png` }) }
    const word = unique()
    const id = await team(page, `Desk ${word}`, { firstReply: 30, closing: 6000 })
    await begin(page, id, `Rosa ${word}`)
    await open(page, `/app/inbox?assignee=any&team=${id}`, locale, theme)
    await expect(page.locator('[data-due]').first()).toBeVisible()
    await checkPage(page)
    await shot('inbox')
    await page.locator('[data-conversation]').first().click()
    await expect(page.locator('[data-clocks]')).toBeVisible()
    await checkPage(page)
    await shot('talk')
    await open(page, '/app/team', locale, theme)
    await page.getByRole('tab').last().click()
    await page.getByRole('listitem').filter({ hasText: `Desk ${word}` }).getByRole('button').first().click()
    const form = page.getByRole('dialog')
    await form.getByRole('checkbox').first().uncheck()
    await expect(form.locator('[data-example] p').first()).toBeVisible()
    await checkPage(page)
    await shot('form')
    await form.locator('[data-example]').scrollIntoViewIfNeeded()
    await shot('form-end')
  })
}
