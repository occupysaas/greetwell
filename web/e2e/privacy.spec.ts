import { readFileSync } from 'node:fs'
import { expect, test, type Page } from '@playwright/test'
import { add, checkPage, colleague, open, unique } from './helpers'

const dialog = (page: Page, name: string | RegExp) => page.getByRole('dialog', { name })
async function contact(page: Page) {
  const name = `Rosa ${unique()}`
  const id = await add(page, '/contacts', { external_id: unique(), name })
  const reply = await page.request.post('/conversations', { data: { from: { type: 'user', id }, body: 'Where is my parcel?' } })
  expect(reply.ok(), await reply.text()).toBe(true)
  return { id, name }
}
async function action(page: Page, name: string, item: string) {
  await dialog(page, name).getByRole('button', { name: 'More actions' }).click()
  await page.getByRole('menuitem', { name: item }).click()
}

test('exports a contact, deletes it, and the log says so', async ({ page }) => {
  const { id, name } = await contact(page)
  await open(page, `/app/contacts?contact=${id}`)
  await action(page, name, 'Export data')
  const form = dialog(page, 'Export data')
  await expect(form).toContainText(name)
  await expect(form.getByLabel('Also private notes')).not.toBeChecked()
  await checkPage(page)
  for (const notes of [false, true]) {
    if (notes) {
      await action(page, name, 'Export data')
      await form.getByLabel('Also private notes').check()
    }
    const downloading = page.waitForEvent('download')
    await form.getByRole('link', { name: 'Download' }).click()
    const download = await downloading
    expect(download.suggestedFilename()).toBe(`contact-${id}.zip`)
    const file = readFileSync(await download.path())
    expect(file.subarray(0, 2).toString()).toBe('PK')
    // The names of the files stand in the archive as they are.
    expect(file.includes('private/notes.json')).toBe(notes)
    await expect(form).toHaveCount(0)
  }

  await action(page, name, 'Delete')
  const sure = dialog(page, 'Delete this contact?')
  await expect(sure).toContainText('Conversations that are deleted: 1')
  await checkPage(page)
  await sure.getByRole('button', { name: 'Delete' }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)

  await open(page, '/app/team')
  await page.getByRole('tab', { name: 'Log' }).click()
  const entries = page.getByRole('list', { name: 'Log' }).getByRole('listitem').filter({ hasText: id })
  await expect(entries).toHaveCount(3)
  await expect(entries.first()).toContainText('Contact deleted')
  await expect(entries.first()).toContainText('Ada Bello')
  await expect(entries.nth(1)).toContainText('With private notes: Yes')
  await expect(page.getByRole('list', { name: 'Log' })).not.toContainText(name)
  await page.getByLabel('What').selectOption('Settings')
  await expect(entries).toHaveCount(0)
  await page.getByLabel('What').selectOption('Data')
  await expect(entries).toHaveCount(3)
  await page.getByLabel('From').fill('2199-01-01')
  await expect(page.getByText('Nothing here')).toBeVisible()
})

test('someone who may not export or delete sees neither', async ({ page, browser, baseURL }) => {
  const { id, name } = await contact(page)
  const theirs = await colleague(browser, baseURL!)
  await open(theirs, `/app/contacts?contact=${id}`)
  await dialog(theirs, name).getByRole('button', { name: 'More actions' }).click()
  await expect(theirs.getByRole('menuitem').first()).toBeVisible()
  await expect(theirs.getByRole('menuitem', { name: 'Export data' })).toHaveCount(0)
  await expect(theirs.getByRole('menuitem', { name: 'Delete' })).toHaveCount(0)
  await theirs.context().close()
})

test('the permission needs all conversations', async ({ page }) => {
  await open(page, '/app/team')
  await page.getByRole('tab', { name: 'Roles' }).click()
  await page.getByRole('button', { name: 'Add a role' }).click()
  const form = page.getByRole('dialog')
  await form.getByLabel('Conversations', { exact: true }).selectOption('all')
  await form.getByLabel('See contacts and companies').check()
  await form.getByLabel(/^Export contacts/).check()
  await form.getByLabel('Conversations', { exact: true }).selectOption('own')
  await expect(form.getByLabel(/^Export contacts/)).toBeDisabled()
})

// The setting is one for everyone, so this is one test. It ends as it began.
test('how long conversations are kept, with only the keyboard', async ({ page }) => {
  await open(page, '/app/team')
  await page.getByRole('tab', { name: 'People' }).focus()
  await page.keyboard.press('End')
  await page.keyboard.press('ArrowLeft')
  await page.keyboard.press('ArrowLeft')
  await expect(page.getByRole('tab', { name: 'Privacy' })).toBeFocused()
  await expect(page.locator('[data-retention]')).toHaveText('Forever. Nothing is deleted by itself.')
  await page.getByRole('button', { name: 'Edit: How long conversations are kept' }).focus()
  await page.keyboard.press('Enter')
  const form = dialog(page, 'How long conversations are kept')
  await form.getByLabel('Keep closed conversations').selectOption('For a time')
  await expect(form.getByText('Conversations that would be deleted now: 0')).toBeVisible()
  await form.getByLabel('Days after the last message').fill('29')
  await page.keyboard.press('Enter')
  await expect(form.getByText('Enter a number from 30 to 3650.')).toBeVisible()
  await checkPage(page)
  await form.getByLabel('Days after the last message').fill('3650')
  // The number has to be there first.
  await page.keyboard.press('Enter')
  await expect(form.getByText('Look at how many would be deleted, then save.')).toBeVisible()
  await expect(form.getByText('Conversations that would be deleted now: 0')).toBeVisible()
  await page.keyboard.press('Enter')
  await expect(form).toHaveCount(0)
  await expect(page.locator('[data-retention]')).toContainText('3650 days')
  await expect(page.getByText('The first are deleted after')).toBeVisible()
  await checkPage(page)
  await page.getByRole('button', { name: 'Edit: How long conversations are kept' }).click()
  await form.getByLabel('Keep closed conversations').selectOption('Forever')
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(page.locator('[data-retention]')).toHaveText('Forever. Nothing is deleted by itself.')
})

for (const [locale, theme, width] of [['en', 'light', 1280], ['he', 'dark', 1280], ['de', 'dark', 320], ['he', 'light', 320]] as const) {
  test(`the tabs in ${locale}, ${theme}, ${width} wide`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 })
    await open(page, '/app/team', locale, theme)
    const tabs = page.getByRole('tab')
    for (const [i, ready] of [[4, page.locator('[data-retention]')], [5, page.locator('[data-action]').first()]] as const) {
      await tabs.nth(i).click()
      await expect(ready).toBeVisible()
      await checkPage(page)
      if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/${locale}-${theme}-${width}-${i}.png` })
    }
  })
}
