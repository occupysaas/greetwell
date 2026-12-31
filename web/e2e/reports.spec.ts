import { expect, test, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { add, checkPage, colleague, open, unique } from './helpers'

async function me(page: Page) {
  return ((await (await page.request.get('/me')).json()) as { id: string }).id
}
/** A team with three conversations: one with a reply, one closed without, and one that waits. */
async function team(page: Page) {
  const name = `Desk ${unique()}`, admin_id = await me(page)
  const id = await add(page, '/api/greetwell/1/teams', { name, distribution: 'manual', members: [] })
  const people: string[] = []
  for (const what of ['answered', 'closed', 'waiting']) {
    people.push(`${what} ${unique()}`)
    const contact = await add(page, '/contacts', { external_id: unique(), name: people.at(-1) })
    const { conversation_id } = (await (await page.request.post('/conversations', { data: { from: { type: 'user', id: contact }, body: 'Hello' } })).json()) as { conversation_id: string }
    const send = async (path: string, data: object) => {
      const reply = await page.request.post(`/conversations/${conversation_id}/${path}`, { data })
      expect(reply.ok(), await reply.text()).toBe(true)
    }
    await send('parts', { message_type: 'assignment', type: 'team', admin_id, assignee_id: id })
    if (what === 'answered') await send('reply', { message_type: 'comment', type: 'admin', admin_id, body: 'Hi' })
    if (what === 'closed') await send('parts', { message_type: 'close', type: 'admin', admin_id })
  }
  return { name, id, people }
}
const numberOf = (page: Page, section: string, label: string) => page.getByRole('region', { name: section }).locator('dl > div').filter({ has: page.getByText(label, { exact: true }) })

test('numbers of a team, and what is behind them', async ({ page }) => {
  await open(page, '/app/')
  const { name, id, people } = await team(page)
  await open(page, '/app/reports')
  await expect(page.getByRole('heading', { name: 'Volume' })).toBeVisible()
  await page.getByLabel('Team', { exact: true }).selectOption({ label: name })
  await page.getByLabel('Period').selectOption({ label: 'Last 7 days' })
  await expect(page).toHaveURL(new RegExp(`days=7&team=${id}$`))
  await expect(numberOf(page, 'Volume', 'New from customers')).toContainText('3Before: 0')
  await expect(numberOf(page, 'Volume', 'Closed')).toContainText('1Before: 0')
  await expect(numberOf(page, 'First reply', 'No reply yet')).toContainText('1')
  await expect(numberOf(page, 'First reply', 'Half waited at most')).toContainText(/\d+ (sec|min)/)
  await expect(page.getByRole('region', { name: 'Teams', exact: true }).getByRole('row', { name })).toBeVisible()
  await checkPage(page)

  // The chart has a table with the same.
  await page.getByRole('button', { name: 'Show as a table' }).click()
  const table = page.getByRole('table', { name: 'New and closed conversations' })
  await expect(table.getByRole('row')).toHaveCount(8)
  await expect(table.getByRole('row').last().getByRole('cell')).toHaveText(['3', '1'])
  const how = page.getByText('How is this counted?').nth(1)
  await how.press('Enter')
  await expect(page.getByText('One that was closed twice counts twice')).toBeVisible()
  await checkPage(page)

  // To the conversation and back.
  await page.getByRole('button', { name: '1 · No reply yet: show the conversations' }).press('Enter')
  const list = page.getByRole('dialog', { name: 'No reply yet' })
  await expect(list.getByRole('listitem')).toHaveCount(1)
  await checkPage(page)
  await list.getByRole('link', { name: people[2] }).click()
  await expect(page.getByRole('heading', { name: people[2] })).toBeVisible()
  await page.goBack()
  await expect(list.getByRole('link', { name: people[2] })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(list).toHaveCount(0)
  await expect(page).toHaveURL(new RegExp(`days=7&team=${id}$`))
  // The list isn't in the way of what was before.
  await page.goBack()
  await expect(page).not.toHaveURL(/reports/)
})

test('the workload can be sorted, and files saved', async ({ page }) => {
  const { id, name } = await team(page)
  await open(page, `/app/reports?team=${id}`)
  const people = page.getByRole('region', { name: 'Teammates', exact: true })
  const header = people.getByRole('columnheader', { name: 'Replies sent' })
  await header.getByRole('button').press('Enter')
  await expect(header).toHaveAttribute('aria-sort', 'descending')
  // Only Ada has one, in this team.
  await expect(people.getByRole('row').nth(1)).toContainText('Ada Bello')
  await header.getByRole('button').press('Enter')
  await expect(header).toHaveAttribute('aria-sort', 'ascending')
  await expect(people.getByRole('row').last()).toContainText('Ada Bello')

  const saving = page.waitForEvent('download')
  await page.getByRole('link', { name: 'A row for each new conversation' }).click()
  const file = await saving
  expect(file.suggestedFilename()).toMatch(/^conversations-\d{4}-\d\d-\d\d-\d{4}-\d\d-\d\d\.csv$/)
  const lines = readFileSync(await file.path(), 'utf8').trim().split('\r\n')
  expect(lines).toHaveLength(4)
  expect(lines[1]).toContain(name)
})

test('days of one’s own', async ({ page }) => {
  await open(page, '/app/reports')
  await page.getByLabel('Period').selectOption({ label: 'Choose days' })
  await page.getByLabel('From', { exact: true }).fill('2026-01-31')
  await page.getByLabel('Until').fill('2026-01-01')
  await expect(page.getByText('A period can have at most 400 days.')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Volume' })).toHaveCount(0)
  await checkPage(page)
  await page.getByLabel('From', { exact: true }).fill('2025-10-01')
  await expect(numberOf(page, 'Volume', 'Closed')).toContainText('0Before: 0')
  await expect(page.getByText('Nothing to measure in this period.')).toHaveCount(2)
  await page.getByRole('button', { name: 'Show as a table' }).click()
  await expect(page.getByRole('columnheader', { name: 'Week from' })).toBeVisible()
  await page.reload()
  await expect(page.getByLabel('From', { exact: true })).toHaveValue('2025-10-01')
})

test('others see only their own row', async ({ page, browser, baseURL }) => {
  const { id } = await team(page)
  const mei = await colleague(browser, baseURL!)
  await open(mei, `/app/reports?team=${id}`)
  await expect(numberOf(mei, 'Volume', 'New from customers')).toContainText('3')
  await expect(mei.getByText('You see your own numbers.')).toBeVisible()
  const rows = mei.getByRole('region', { name: 'Teammates', exact: true }).getByRole('row')
  await expect(rows).toHaveCount(2)
  await expect(rows.last()).toContainText('Mei Tanaka')
  await mei.context().close()
})

for (const [locale, theme, width] of [['he', 'light', 390], ['de', 'dark', 390], ['fr', 'dark', 1280], ['pt-BR', 'light', 768]] as const) {
  test(`reports in ${locale}, ${theme}, ${width} wide`, async ({ page }, info) => {
    const { id } = await team(page)
    await page.setViewportSize({ width, height: 900 })
    await open(page, `/app/reports?team=${id}`, locale, theme)
    await expect(page.locator('[data-report] table')).toHaveCount(2)
    for (const one of await page.locator('details').all()) await one.locator('summary').click()
    await checkPage(page)
    await page.screenshot({ path: info.outputPath('reports.png'), fullPage: true })
    if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/reports-${locale}.png`, fullPage: true })
  })
}
