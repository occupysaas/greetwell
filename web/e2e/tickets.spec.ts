import { expect, test } from '@playwright/test'
import { add, checkPage, open, unique } from './helpers'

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

test('a linked ticket asks before a half-written answer is lost', async ({ page }) => {
  await open(page, '/app/inbox')
  const word = unique()
  const contact = await add(page, '/contacts', { email: `robin-${word}@example.com` })
  const type = await add(page, '/api/greetwell/1/ticket-types', { name: 'Recall ' + word, category: 'Tracker' })
  const message = await page.request.post('/conversations', { data: { from: { type: 'user', id: contact }, body: 'Flat tyre ' + word } })
  const conversation = (await message.json()).conversation_id as string
  await add(page, '/api/greetwell/1/tickets', { type, contact, link: conversation, fields: { _default_title_: 'Batch ' + word } })

  await page.goto('/app/inbox?conversation=' + conversation)
  const dialog = page.locator('dialog[open]').first()
  const answer = dialog.locator('textarea').first()
  const linked = dialog.getByRole('link', { name: 'Batch ' + word })
  const question = page.getByRole('dialog', { name: 'Discard your changes?' })
  await answer.fill('Nearly done')
  await linked.click()
  await expect(question).toBeVisible()
  await checkPage(page)
  await question.getByRole('button', { name: 'Keep editing' }).click()
  await expect(answer).toHaveValue('Nearly done')
  await linked.click()
  await question.getByRole('button', { name: 'Discard' }).click()
  await expect(page).not.toHaveURL(new RegExp('conversation=' + conversation + '$'))
  await expect(dialog.getByRole('heading', { name: 'Batch ' + word })).toBeVisible()

  // Back is asked about too, and closing asks only once.
  await dialog.locator('textarea').first().fill('A note')
  await page.goBack()
  await expect(question).toBeVisible()
  await question.getByRole('button', { name: 'Keep editing' }).click()
  await expect(dialog.locator('textarea').first()).toHaveValue('A note')
  await page.keyboard.press('Escape')
  await dialog.getByRole('button', { name: 'Discard' }).click()
  await expect(page.locator('dialog[open]')).toHaveCount(0)
})
