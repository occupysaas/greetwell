import { expect, test } from '@playwright/test'
import { checkPage, open, unique } from './helpers'

for (const language of ['en', 'he']) {
  test('an administrator makes a ticket type by keyboard in ' + language, async ({ page }) => {
    const he = language === 'he'
    const name = 'Bicycle repair ' + unique()
    await open(page, '/app/team', language)
    const tickets = page.getByRole('tab', { name: he ? 'פניות' : 'Tickets', exact: true })
    await tickets.press('Enter')
    const create = page.locator('[data-ticket-new]')
    await expect(create).toBeEnabled()
    await checkPage(page)

    await create.press('Enter')
    const form = page.getByRole('dialog')
    const field = form.getByRole('textbox').first()
    await expect(field).toBeFocused()
    await page.keyboard.type(name)
    await checkPage(page)
    await form.locator('button[type=submit]').press('Enter')
    await expect(form).toHaveCount(0)
    await expect(page.getByRole('button', { name })).toBeVisible()
  })
}
