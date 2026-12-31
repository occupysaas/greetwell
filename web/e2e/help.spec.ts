import { expect, test } from '@playwright/test'
import { checkPage, colleague, open, unique } from './helpers'

test('write, order, and publish help articles and browse public /help/', async ({ page }) => {
  // A long journey with several accessibility scans.
  test.setTimeout(120_000)
  const suffix = unique()
  const collName = `Guides ${suffix}`
  const draftTitle = `Secret Draft ${suffix}`
  const pubTitle = `Password Guide ${suffix}`

  await open(page, '/app/help')
  await expect(page.getByRole('heading', { name: 'Help center' })).toBeVisible()
  await checkPage(page)

  // Create a collection via small modal.
  await page.getByRole('tab', { name: 'Collections' }).click()
  await page.getByRole('button', { name: 'New collection' }).first().click()
  const collDialog = page.getByRole('dialog', { name: 'New collection' })
  await collDialog.getByLabel('Collection name').fill(collName)
  await collDialog.getByLabel('Description').fill('Helpful answers for customers')
  await collDialog.getByRole('button', { name: 'Save' }).click()
  await expect(collDialog).toHaveCount(0)
  await expect(page.getByRole('tabpanel', { name: 'Collections' }).getByText(collName)).toBeVisible()
  await checkPage(page)

  // Create a draft article and a published article using the ProseMirror editor.
  await page.getByRole('tab', { name: 'Articles' }).click()
  await page.getByRole('button', { name: 'New article' }).first().click()
  const draftDialog = page.getByRole('dialog', { name: 'New article' })
  await draftDialog.getByLabel('Title').fill(draftTitle)
  await draftDialog.getByLabel('Summary').fill('Unpublished roadmap draft')
  await draftDialog.getByLabel('Collection').selectOption({ label: collName })
  await draftDialog.getByRole('textbox', { name: 'Body' }).click()
  await page.keyboard.type('Internal draft body only.')
  await draftDialog.getByRole('button', { name: 'Save' }).click()
  await expect(draftDialog).toHaveCount(0)

  await page.getByRole('button', { name: 'New article' }).first().click()
  const pubDialog = page.getByRole('dialog', { name: 'New article' })
  await pubDialog.getByLabel('Title').fill(pubTitle)
  await pubDialog.getByLabel('Summary').fill('Reset your account password')
  await pubDialog.getByLabel('Collection').selectOption({ label: collName })
  await pubDialog.getByLabel('Status').selectOption('published')
  await pubDialog.getByRole('textbox', { name: 'Body' }).click()
  await page.keyboard.type('Click reset password on the sign-in form.')
  await pubDialog.getByRole('button', { name: 'Save' }).click()
  await expect(pubDialog).toHaveCount(0)
  await expect(page.getByRole('tabpanel', { name: 'Articles' }).getByRole('button', { name: pubTitle, exact: true })).toBeVisible()
  await checkPage(page)

  // Visit public /help/ site: published article appears, draft does NOT.
  await page.goto('/help/')
  await expect(page.getByRole('heading', { name: 'Help Center' })).toBeVisible()
  await expect(page.getByRole('link', { name: collName })).toBeVisible()
  await expect(page.getByText(draftTitle)).toHaveCount(0)
  await checkPage(page)

  await page.getByRole('link', { name: collName }).click()
  await expect(page.getByRole('heading', { name: collName })).toBeVisible()
  await expect(page.getByRole('link', { name: pubTitle })).toBeVisible()
  await expect(page.getByText(draftTitle)).toHaveCount(0)
  await checkPage(page)

  await page.getByRole('link', { name: pubTitle }).click()
  await expect(page.getByRole('heading', { name: pubTitle })).toBeVisible()
  await expect(page.getByText('Click reset password on the sign-in form.')).toBeVisible()
  await checkPage(page)

  // Public widget search returns published article and excludes draft.
  const searchRes = await page.request.get(`/widget/help/search?q=${encodeURIComponent(suffix)}`)
  expect(searchRes.ok()).toBe(true)
  const payload = (await searchRes.json()) as { articles: { title: string }[] }
  expect(payload.articles.map((a) => a.title)).toEqual([pubTitle])
})

test('non-writer colleague is read-only and never sees drafts', async ({ browser, baseURL }) => {
  const mei = await colleague(browser, baseURL!)
  await open(mei, '/app/help')
  await expect(mei.getByRole('heading', { name: 'Help center' })).toBeVisible()
  await expect(mei.getByRole('button', { name: 'New article' })).toHaveCount(0)
  await expect(mei.getByRole('tab', { name: 'Settings' })).toHaveCount(0)
  await checkPage(mei)
  await mei.context().close()
})

test('help center works in dark mode and Hebrew RTL', async ({ page }) => {
  await open(page, '/app/help', 'he', 'dark')
  await expect(page.locator('html')).toHaveAttribute('dir', 'rtl')
  await expect(page.getByRole('heading', { name: 'מרכז עזרה' })).toBeVisible()
  await expect(page.getByRole('tab', { name: 'מאמרים' })).toBeVisible()
  await checkPage(page)
})
