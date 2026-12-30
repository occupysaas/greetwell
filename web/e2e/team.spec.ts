import { expect, test } from '@playwright/test'
import { checkPage, open } from './helpers'
import { password } from './setup'

const unique = () => Math.random().toString(36).slice(2, 10)

test('a role decides what someone sees', async ({ page, browser, baseURL }) => {
  const word = unique()
  await open(page, '/app/team')
  await page.getByRole('tab', { name: 'Roles' }).click()
  await page.getByRole('button', { name: 'Add a role' }).click()
  const form = page.getByRole('dialog')
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('Enter a name.')).toBeVisible()
  await form.getByLabel('Name', { exact: true }).fill(`Reader ${word}`)
  await form.getByLabel('Conversations', { exact: true }).selectOption('none')
  await expect(form.getByLabel('Write in conversations')).toBeDisabled()
  await expect(form.getByLabel('Change contacts and companies')).toBeDisabled()
  await form.getByLabel('See contacts and companies').check()
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('listitem').filter({ hasText: `Reader ${word}` })).toBeVisible()

  await page.getByRole('tab', { name: 'People' }).click()
  await page.getByRole('button', { name: 'Add a person' }).click()
  await form.getByLabel('Name', { exact: true }).fill(`Mei ${word}`)
  await form.getByLabel('Email address').fill(`${word}@example.com`)
  await form.getByLabel('Role').selectOption(`Reader ${word}`)
  await form.getByLabel('Password').fill('short')
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('Use 12 to 128 characters.')).toBeVisible()
  await form.getByLabel('Password').fill(password)
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form).toHaveCount(0)
  await page.getByLabel('Search by name or email').fill(word)
  await expect(page.getByText(`${word}@example.com`)).toBeVisible()

  const context = await browser.newContext({ baseURL, storageState: { cookies: [], origins: [] } })
  const theirs = await context.newPage()
  expect((await theirs.request.post('/api/greetwell/1/session', { data: { email: `${word}@example.com`, password } })).ok()).toBe(true)
  await open(theirs, '/app/contacts')
  await expect(theirs.getByRole('tab', { name: 'Leads' })).toBeVisible()
  await expect(theirs.getByRole('button', { name: 'New contact' })).toHaveCount(0)
  await open(theirs, '/app/team')
  await expect(theirs).toHaveURL(/\/app\/$/)

  await page.getByRole('button', { name: `Edit: Mei ${word}` }).click()
  await form.getByLabel('Can sign in').uncheck()
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Inactive')).toBeVisible()
  await theirs.goto('/app/')
  await expect(theirs).toHaveURL(/\/app\/sign-in$/)
  await context.close()
})

for (const [locale, theme] of [['en', 'dark'], ['de', 'light'], ['he', 'light']] as const) {
  test(`the team in ${locale}, ${theme}`, async ({ page }) => {
    await open(page, '/app/team', locale, theme)
    await expect(page.locator('main li').first()).toBeVisible()
    await checkPage(page)
    await page.locator('main li button').first().click()
    await expect(page.getByRole('dialog')).toBeVisible()
    await checkPage(page)
    await page.keyboard.press('Escape')
    await page.getByRole('tab').last().click()
    await page.locator('main li button:visible').first().click()
    await expect(page.getByRole('dialog').locator('fieldset')).toBeVisible()
    await checkPage(page)
  })
}
