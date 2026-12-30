import { execFileSync } from 'node:child_process'
import { expect, test, type Page } from '@playwright/test'
import { checkPage, open } from './helpers'
import { password } from './setup'

// The tests share one database, so each makes people with names of its own.
const unique = () => Math.random().toString(36).slice(2, 10)
async function add(page: Page, path: string, data: object) {
  const reply = await page.request.post(path, { data })
  expect(reply.status(), await reply.text()).toBeLessThan(300)
  return (await reply.json()).id as string
}
const dialog = (page: Page, name: string) => page.getByRole('dialog', { name, exact: true })

test('from a new contact to a merge', async ({ page }) => {
  const word = unique()
  const [name, email] = [`Rosa ${word}`, `${word}@example.com`]
  const lead = await add(page, '/contacts', { role: 'lead', email, phone: '+1 555 0100' })
  await add(page, `/contacts/${lead}/notes`, { body: 'Asked about brakes' })
  await add(page, '/api/greetwell/1/companies', { name: `Hill ${word}` })

  await open(page, '/app/contacts')
  await page.getByRole('button', { name: 'New contact' }).click()
  const form = dialog(page, 'New contact')
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('Enter a name, an email address')).toBeVisible()
  await form.getByLabel('Name', { exact: true }).fill(name)
  await form.getByLabel('Email address').fill(email)
  await form.getByRole('button', { name: 'Save' }).click()

  const profile = dialog(page, name)
  await expect(profile.getByRole('link', { name: email }).first()).toBeVisible()
  await profile.getByLabel('New note').fill('<b>Tea</b> & cake\nat 5')
  await profile.getByRole('button', { name: 'Add note' }).click()
  await expect(profile.getByText('<b>Tea</b> & cake')).toBeVisible()

  await profile.getByRole('button', { name: 'Add a company' }).click()
  const attach = dialog(page, 'Add a company')
  await attach.getByRole('combobox').fill(word)
  await attach.getByRole('option', { name: `Hill ${word}` }).click()
  await attach.getByRole('button', { name: 'Add', exact: true }).click()
  await expect(profile.getByRole('link', { name: `Hill ${word}` })).toBeVisible()

  await profile.getByRole('button', { name: 'Merge' }).click()
  await dialog(page, 'Merge these contacts?').getByRole('button', { name: 'Merge' }).click()
  await expect(profile.getByText('Asked about brakes')).toBeVisible()
  await expect(profile.getByRole('link', { name: '+1 555 0100' })).toBeVisible()
  await expect(profile.getByText('Maybe the same person')).toHaveCount(0)
  expect((await page.request.get(`/contacts/${lead}`)).status()).toBe(404)

  // The company leads back to the person.
  await profile.getByRole('link', { name: `Hill ${word}` }).click()
  await dialog(page, `Hill ${word}`).getByRole('link', { name }).click()
  await expect(profile).toBeVisible()
  await profile.getByRole('button', { name: 'More actions' }).click()
  await page.getByRole('menuitem', { name: 'Archive' }).click()
  await expect(profile.getByText('Archived')).toBeVisible()
  await profile.getByRole('button', { name: 'Close' }).click()
  await page.getByLabel('Search by name').fill(word)
  await expect(page.getByText('Nothing matches your search.')).toBeVisible()
  await page.getByRole('tab', { name: 'Archived' }).click()
  await page.getByRole('link', { name }).click()
  await profile.getByRole('button', { name: 'More actions' }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  await dialog(page, 'Delete this contact?').getByRole('button', { name: 'Delete' }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.getByText('Nothing matches your search.')).toBeVisible()
})

test('says who is already there, and asks before a note is lost', async ({ page }) => {
  const word = unique()
  await add(page, '/contacts', { email: `${word}@example.com`, name: word })
  await open(page, '/app/contacts')
  await page.getByRole('button', { name: 'New contact' }).click()
  const form = dialog(page, 'New contact')
  await form.getByLabel('Email address').fill(`${word}@example.com`)
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('Another contact already has this.')).toBeVisible()
  await page.keyboard.press('Escape')
  await form.getByRole('button', { name: 'Discard' }).click()

  await page.getByLabel('Search by name').fill(word)
  await page.getByRole('link', { name: word }).click()
  const profile = dialog(page, word)
  await profile.getByLabel('New note').fill('Not saved')
  await page.keyboard.press('Escape')
  await expect(profile.getByLabel('New note')).toHaveValue('Not saved')
  await profile.getByRole('button', { name: 'Discard' }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
})

test('a new company, changed and deleted', async ({ page }) => {
  const name = `River ${unique()}`
  await open(page, '/app/companies')
  await page.getByRole('button', { name: 'New company' }).click()
  const form = dialog(page, 'New company')
  await form.getByLabel('Name', { exact: true }).fill(name)
  await form.getByLabel('Website').fill('javascript:alert(1)')
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('Enter a web address.')).toBeVisible()
  await form.getByLabel('Website').fill('river.example')
  await form.getByRole('button', { name: 'Save' }).click()
  const profile = dialog(page, name)
  await expect(profile.getByRole('link', { name: 'river.example' })).toHaveAttribute('href', 'https://river.example')
  await profile.getByRole('button', { name: 'Edit' }).click()
  await dialog(page, 'Edit company').getByLabel('Employees').fill('12')
  await dialog(page, 'Edit company').getByRole('button', { name: 'Save' }).click()
  await expect(profile.getByText('12', { exact: true })).toBeVisible()
  await profile.getByRole('button', { name: 'Delete' }).click()
  await dialog(page, 'Delete this company?').getByRole('button', { name: 'Delete' }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.getByRole('link', { name })).toHaveCount(0)
})

test.describe('someone who is not an administrator', () => {
  test.use({ storageState: { cookies: [], origins: [] } })
  test('can edit, but not delete', async ({ page }) => {
    const email = `mei-${unique()}@example.com`
    execFileSync('../greetwell', ['add-user', '-email', email, '-name', 'Mei Tanaka'], { input: password })
    expect((await page.request.post('/api/greetwell/1/session', { data: { email, password } })).ok()).toBe(true)
    const [contact, company] = [await add(page, '/contacts', { role: 'lead', name: 'Noa' }), await add(page, '/api/greetwell/1/companies', { name: 'Lake' })]
    await open(page, `/app/contacts?contact=${contact}`)
    await dialog(page, 'Noa').getByRole('button', { name: 'More actions' }).click()
    await expect(page.getByRole('menuitem', { name: 'Archive' })).toBeVisible()
    await expect(page.getByRole('menuitem', { name: 'Delete' })).toHaveCount(0)
    await page.goto(`/app/companies?company=${company}`)
    await expect(dialog(page, 'Lake').getByRole('button', { name: 'Edit' })).toBeVisible()
    await expect(dialog(page, 'Lake').getByRole('button', { name: 'Delete' })).toHaveCount(0)
  })
})

for (const [locale, theme] of [['en', 'dark'], ['de', 'light'], ['he', 'dark']] as const) {
  test(`contacts and companies in ${locale}, ${theme}`, async ({ page }) => {
    const word = unique()
    // Long, without a space, and with a direction of its own.
    const name = `נועה ${'Donaudampfschifffahrt'.repeat(4)}`
    const contact = await add(page, '/contacts', { external_id: word, email: `${word}@example.com`, name, signed_up_at: 1700000000 })
    await add(page, '/contacts', { role: 'lead', email: `${word}@example.com` })
    const company = await add(page, '/api/greetwell/1/companies', { name, website: 'https://example.com', plan: 'Gold', size: 3 })
    await add(page, `/contacts/${contact}/companies`, { id: company })
    await add(page, `/contacts/${contact}/notes`, { body: 'x'.repeat(300) })

    await open(page, '/app/contacts', locale, theme)
    await expect(page.locator('main li').first()).toBeVisible()
    await checkPage(page)
    await page.goto(`/app/contacts?contact=${contact}`)
    await expect(page.locator('dialog[open] section')).toHaveCount(4)
    await checkPage(page)
    await page.goto('/app/companies')
    await expect(page.locator('main li').first()).toBeVisible()
    await checkPage(page)
    await page.goto(`/app/companies?company=${company}`)
    await expect(page.locator('dialog[open] li')).toHaveCount(1)
    await checkPage(page)
  })
}
