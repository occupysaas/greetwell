import { expect, test } from '@playwright/test'
import { checkPage, colleague, open, unique } from './helpers'

test('adds a mailbox, receives inbound email, shows ignored mail, rotates token, and removes it', async ({ page }) => {
  const tag = unique()
  const address = `support-${tag}@example.com`

  await open(page, '/app/email')
  await expect(page.getByRole('heading', { name: 'Email' })).toBeVisible()
  await checkPage(page)

  // Add a mailbox.
  await page.getByRole('button', { name: 'Add a mailbox' }).first().click()
  const dialog = page.getByRole('dialog', { name: 'Add a mailbox' })
  await dialog.getByLabel('Name').fill(`Support ${tag}`)
  await dialog.getByLabel('Email address').fill(address)
  await dialog.getByLabel('Reply domain').fill('mail.example.com')
  await dialog.getByLabel('Offline handoff delay (seconds)').fill('90')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toHaveCount(0)

  // One-time ingest token is displayed.
  const tokenBanner = page.locator('[data-ingest-token]')
  await expect(tokenBanner).toBeVisible()
  const tokenText = (await tokenBanner.locator('bdi').first().textContent())?.trim() ?? ''
  expect(tokenText).toMatch(/^gw_in_/)
  const endpointText = (await tokenBanner.locator('code').textContent())?.trim() ?? ''
  expect(endpointText).toMatch(/^\/api\/greetwell\/1\/mailboxes\/\d+\/inbound$/)
  await checkPage(page)

  // Deliver a valid customer email and an auto-submitted email through the inbound endpoint.
  const subject = `Parcel question ${tag}`
  const bodyText = `Where is my order ${tag}?`
  const quotedLine = `Earlier thread ${tag}`
  const inboundOk = await page.request.post(endpointText, {
    headers: { Authorization: `Bearer ${tokenText}`, 'Content-Type': 'message/rfc822' },
    data: `From: Rosa Diaz <rosa-${tag}@example.com>\r\nTo: ${address}\r\nSubject: ${subject}\r\nMessage-ID: <msg-${tag}@example.com>\r\n\r\n${bodyText}\r\n\r\nOn Mon, Ada wrote:\r\n> ${quotedLine}\r\n`,
  })
  expect(inboundOk.ok(), await inboundOk.text()).toBe(true)
  const inboundOkBody = await inboundOk.json()
  expect(inboundOkBody.status).toBe('created')
  const convId = inboundOkBody.conversation_id as string

  const inboundIgnored = await page.request.post(endpointText, {
    headers: { Authorization: `Bearer ${tokenText}`, 'Content-Type': 'message/rfc822' },
    data: `From: Auto <auto-${tag}@example.com>\r\nTo: ${address}\r\nSubject: OOO ${tag}\r\nMessage-ID: <ooo-${tag}@example.com>\r\nAuto-Submitted: auto-replied\r\n\r\nOut of office.\r\n`,
  })
  expect(inboundIgnored.ok(), await inboundIgnored.text()).toBe(true)
  expect((await inboundIgnored.json()).status).toBe('ignored')

  // Check ignored emails tab shows the suppressed message with reason.
  await page.getByRole('tab', { name: 'Ignored emails' }).click()
  const ignoredItem = page.locator('[data-ignored-reason="auto_submitted"]').filter({ hasText: `OOO ${tag}` })
  await expect(ignoredItem).toBeVisible()
  await expect(ignoredItem).toContainText('Auto-submitted message')
  await checkPage(page)

  // Filter by a different reason hides it, then restoring reveals it.
  await page.getByLabel('Reason').selectOption('bounce')
  await expect(ignoredItem).toHaveCount(0)
  await page.getByLabel('Reason').selectOption('')
  await expect(ignoredItem).toBeVisible()

  // Switch back to Mailboxes, rotate token, edit, and delete mailbox.
  await page.getByRole('tab', { name: 'Mailboxes' }).click()
  const row = page.locator('[data-mailbox]').filter({ hasText: address })
  await expect(row).toBeVisible()

  await row.getByRole('button', { name: `Rotate token: Support ${tag}` }).click()
  const rotateDialog = page.getByRole('dialog', { name: 'Rotate ingest token?' })
  await rotateDialog.getByRole('button', { name: 'Rotate token' }).click()
  await expect(rotateDialog).toHaveCount(0)
  await expect(tokenBanner).toBeVisible()
  await expect(tokenBanner.locator('bdi').first()).not.toHaveText(tokenText)
  await expect(tokenBanner.locator('bdi').first()).toHaveText(/^gw_in_/)

  await row.getByRole('button', { name: `Delete: Support ${tag}` }).click()
  await page.getByRole('dialog', { name: 'Remove this mailbox?' }).getByRole('button', { name: 'Delete' }).click()
  await expect(row).toHaveCount(0)

  // Verify the customer email conversation landed in the inbox with folded quoted text.
  await open(page, `/app/inbox?assignee=any&conversation=${convId}`)
  await expect(page.getByText(bodyText).first()).toBeVisible()
  const quotedDetails = page.locator('[data-quoted-email]')
  await expect(quotedDetails).toBeVisible()
  await expect(quotedDetails).not.toHaveAttribute('open', '')
  await quotedDetails.locator('summary').click()
  await expect(quotedDetails).toContainText(quotedLine)
  await checkPage(page)
})

test('a non-administrator cannot open Email settings', async ({ browser, baseURL }) => {
  const theirs = await colleague(browser, baseURL!)
  await open(theirs, '/app/')
  await expect(theirs.getByRole('link', { name: 'Email' })).toHaveCount(0)
  await theirs.goto('/app/email')
  await expect(theirs).toHaveURL(/\/app\/$/)
  await theirs.context().close()
})

for (const [locale, theme, width] of [['en', 'light', 1280], ['he', 'dark', 1280], ['de', 'dark', 320], ['he', 'light', 320]] as const) {
  test(`email page accessible in ${locale}, ${theme}, ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 })
    await open(page, '/app/email', locale, theme)
    await checkPage(page)
    await page.getByRole('tab').nth(1).click()
    await checkPage(page)
  })
}
