import { execFileSync } from 'node:child_process'
import { expect, test, type Page } from '@playwright/test'
import { checkPage, open } from './helpers'
import { password } from './setup'

const unique = () => Math.random().toString(36).slice(2, 10)
async function post(page: Page, path: string, data: object) {
  const reply = await page.request.post(path, { data })
  expect(reply.status(), await reply.text()).toBeLessThan(300)
  return (await reply.json()) as Record<string, unknown>
}
const dialog = (page: Page, name: string) => page.getByRole('dialog', { name, exact: true })

test('custom attributes, tags, and segments work across admin, contacts, and inbox', async ({ page }) => {
  const w = unique()
  const attrName = `tier_${w}`
  const tagName = `VIP_${w}`
  const segName = `Gold_${w}`

  // 1. Admin creates a custom attribute and a tag.
  await open(page, '/app/team')
  await page.getByRole('tab', { name: 'Attributes & tags' }).click()
  await page.getByRole('button', { name: 'Add attribute' }).click()
  const attrDlg = dialog(page, 'Add attribute')
  await attrDlg.getByLabel('Name', { exact: true }).fill(attrName)
  await attrDlg.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText(attrName)).toBeVisible()

  await page.getByRole('button', { name: 'Add tag' }).click()
  const tagDlg = dialog(page, 'Add tag')
  await tagDlg.getByLabel('Name', { exact: true }).fill(tagName)
  await tagDlg.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText(tagName)).toBeVisible()

  // 2. Create two contacts (one matching the custom attribute, one not) and verify tag attach & segment filter.
  const goldContact = await post(page, '/contacts', {
    name: `GoldPerson ${w}`,
    email: `gold-${w}@example.com`,
    custom_attributes: { [attrName]: 'gold' },
  })
  await post(page, '/contacts', {
    name: `SilverPerson ${w}`,
    email: `silver-${w}@example.com`,
    custom_attributes: { [attrName]: 'silver' },
  })

  await open(page, `/app/contacts?contact=${goldContact.id}`)
  const profile = dialog(page, `GoldPerson ${w}`)
  await expect(profile.getByText('gold', { exact: true })).toBeVisible()
  await profile.getByLabel('Add tag').selectOption({ label: tagName })
  await profile.getByRole('button', { name: 'Add', exact: true }).click()
  await expect(profile.getByText(tagName)).toBeVisible()
  await profile.getByRole('button', { name: 'Close' }).click()

  // 3. Create a saved contact segment matching custom_attributes.<attrName> = gold.
  await page.getByRole('button', { name: 'New segment' }).click()
  const segDlg = dialog(page, 'New segment')
  await segDlg.getByLabel('Name', { exact: true }).fill(segName)
  await segDlg.getByLabel('Field').selectOption(`custom_attributes.${attrName}`)
  await segDlg.getByLabel('Condition').selectOption('=')
  await segDlg.getByLabel('Value').fill('gold')
  await segDlg.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('link', { name: `GoldPerson ${w}` })).toBeVisible()
  await expect(page.getByRole('link', { name: `SilverPerson ${w}` })).toHaveCount(0)

  // The segment can be renamed and deleted.
  const renamed = `Best_${w}`
  await page.getByRole('button', { name: 'Edit segment' }).click()
  const editDlg = dialog(page, 'Edit segment')
  await expect(editDlg.getByLabel('Value')).toHaveValue('gold')
  await editDlg.getByLabel('Name', { exact: true }).fill(renamed)
  await editDlg.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByLabel('Segment', { exact: true }).locator('option:checked')).toHaveText(`${renamed} (1)`)
  await page.getByRole('button', { name: 'Delete segment' }).click()
  await dialog(page, 'Delete segment').getByRole('button', { name: 'Delete' }).click()
  await expect(page.getByRole('link', { name: `SilverPerson ${w}` })).toBeVisible()

  // 4. Tag a conversation and verify it appears under the tag view in Inbox.
  const conv = await post(page, '/conversations', {
    from: { type: 'user', id: goldContact.id },
    body: `Help ${w}`,
  })
  const convId = String(conv.conversation_id ?? conv.id)
  await open(page, `/app/inbox?assignee=any&conversation=${convId}`)
  const convDlg = dialog(page, `GoldPerson ${w}`)
  await convDlg.getByLabel('Add tag').selectOption({ label: tagName })
  await convDlg.getByRole('button', { name: 'Add', exact: true }).click()
  await expect(convDlg.getByText(tagName)).toBeVisible()
  await convDlg.getByRole('button', { name: 'Close', exact: true }).first().click()
  await page.goto(`/app/inbox?assignee=any`)
  await expect(page.getByRole('listitem').filter({ hasText: `Help ${w}` })).toContainText(tagName)

  await checkPage(page)
})

test('custom attributes change in the forms for contacts, companies and conversations', async ({ page }) => {
  const w = unique()
  const define = (model: string, name: string, data_type: string, more = {}) => post(page, '/data_attributes', { model, name: `${name}_${w}`, label: `${name} ${w}`, data_type, ...more })
  await define('contact', 'Level', 'options', { options: [{ value: 'gold' }, { value: 'silver' }] })
  await define('contact', 'Seats', 'integer')
  await define('contact', 'Renewal', 'date')
  await define('contact', 'Partner', 'boolean')
  await define('company', 'Region', 'string')
  await define('conversation', 'Topic', 'string')
  const contact = await post(page, '/contacts', { name: `Rosa ${w}`, email: `rosa-${w}@example.com`, custom_attributes: { [`Level_${w}`]: 'gold' } })
  const fact = (label: string) => page.locator('dl > div').filter({ hasText: `${label} ${w}` }).locator('dd')

  await open(page, `/app/contacts?contact=${contact.id}`)
  await expect(fact('Level')).toHaveText('gold')
  await dialog(page, `Rosa ${w}`).getByRole('button', { name: 'Edit', exact: true }).click()
  const form = dialog(page, 'Edit contact')
  await expect(form.getByLabel(`Level ${w}`)).toHaveValue('gold')
  await form.getByLabel(`Level ${w}`).selectOption('')
  await form.getByLabel(`Seats ${w}`).fill('many')
  await form.getByLabel(`Renewal ${w}`).fill('2027-03-01')
  await form.getByLabel(`Partner ${w}`).selectOption('No')
  await checkPage(page)
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByLabel(`Seats ${w}`)).toHaveAccessibleDescription('Enter a whole number.')
  await form.getByLabel(`Seats ${w}`).fill('0')
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form).toHaveCount(0)
  await expect(fact('Seats')).toHaveText('0')
  await expect(fact('Renewal')).toHaveText('Mar 1, 2027')
  await expect(fact('Partner')).toHaveText('No')
  await expect(fact('Level')).toHaveCount(0)

  await open(page, '/app/companies')
  await page.getByRole('button', { name: 'New company' }).click()
  const company = dialog(page, 'New company')
  await company.getByLabel('Name', { exact: true }).fill(`Lake ${w}`)
  await company.getByLabel(`Region ${w}`).fill('North')
  await company.getByRole('button', { name: 'Save' }).click()
  await expect(company).toHaveCount(0)
  if (!(await dialog(page, `Lake ${w}`).isVisible())) await page.getByRole('link', { name: `Lake ${w}` }).click()
  await expect(fact('Region')).toHaveText('North')

  const conv = await post(page, '/conversations', { from: { type: 'user', id: contact.id }, body: `Help ${w}` })
  await open(page, `/app/inbox?assignee=any&conversation=${String(conv.conversation_id ?? conv.id)}`)
  await dialog(page, `Rosa ${w}`).getByRole('button', { name: 'Edit attributes' }).click()
  const edit = dialog(page, 'Edit attributes')
  await edit.getByLabel(`Topic ${w}`).fill('Brakes')
  await edit.getByRole('button', { name: 'Save' }).click()
  await expect(fact('Topic')).toHaveText('Brakes')
  await checkPage(page)
})

test('what is typed while the segment form loads stays', async ({ page }) => {
  const attribute = `early_${unique()}`
  await post(page, '/data_attributes', { name: attribute, model: 'contact', data_type: 'string' })
  await open(page, '/app/contacts')
  let go = () => {}
  const wait = new Promise<void>((resolve) => { go = resolve })
  await page.route('**/data_attributes*', async (route) => { await wait; await route.continue() })
  await page.getByRole('button', { name: 'New segment' }).click()
  const name = dialog(page, 'New segment').getByLabel('Name', { exact: true })
  await name.fill('Typed early')
  go()
  await expect(dialog(page, 'New segment').getByLabel('Field').locator('option', { hasText: attribute })).toHaveCount(1)
  await expect(name).toHaveValue('Typed early')
})

test.describe('own-only role hides tagged conversations', () => {
  test.use({ storageState: { cookies: [], origins: [] } })
  test('restricted teammate sees 0 hidden conversations on tag counts', async ({ page }) => {
    const w = unique()
    const email = `own-${w}@example.com`
    execFileSync('../greetwell', ['add-user', '-email', email, '-name', `Own ${w}`], { input: password })
    // Sign in as admin first to set up an own-only role and a hidden tagged conversation.
    expect((await page.request.post('/api/greetwell/1/session', { data: { email: process.env.E2E_EMAIL!, password } })).ok()).toBe(true)
    const role = await post(page, '/api/greetwell/1/roles', {
      name: `OwnRole ${w}`,
      conversations: 'own',
      permissions: ['write_conversations', 'see_contacts'],
    })
    const peopleRes = await page.request.get(`/api/greetwell/1/people?q=${encodeURIComponent(email)}`)
    const people = (await peopleRes.json()) as { people: { id: string }[] }
    const userId = people.people[0]!.id
    expect((await page.request.put(`/api/greetwell/1/people/${userId}`, {
      data: { name: `Own ${w}`, administrator: false, active: true, role: role.id },
    })).ok()).toBe(true)
    const contact = await post(page, '/contacts', { email: `secret-${w}@example.com`, name: `Secret ${w}` })
    const hidden = await post(page, '/conversations', { from: { type: 'user', id: contact.id }, body: `Private ${w}` })
    const hiddenId = String(hidden.conversation_id ?? hidden.id)
    await post(page, `/conversations/${hiddenId}/parts`, { message_type: 'assignment', type: 'admin', admin_id: '1', assignee_id: '1' })
    const tag = await post(page, '/tags', { name: `SecretTag_${w}` })
    await post(page, `/conversations/${hiddenId}/tags`, { id: tag.id, admin_id: '1' })

    // Switch session to the own-only teammate.
    await page.request.delete('/api/greetwell/1/session')
    expect((await page.request.post('/api/greetwell/1/session', { data: { email, password } })).ok()).toBe(true)

    const viewsRes = await page.request.get('/api/greetwell/1/inbox-views')
    const views = (await viewsRes.json()) as { tags: { id: string; open: number }[] }
    const secretView = views.tags.find((x) => x.id === tag.id)
    expect(secretView?.open).toBe(0)

    const inboxRes = await page.request.get(`/api/greetwell/1/inbox?state=open&assignee=any&tag=${tag.id}`)
    const inbox = (await inboxRes.json()) as { conversations: unknown[] }
    expect(inbox.conversations).toHaveLength(0)
  })
})

for (const [locale, theme] of [['en', 'dark'], ['he', 'light']] as const) {
  test(`attributes & tags admin page in ${locale}, ${theme}`, async ({ page }) => {
    await page.addInitScript(({ l, th }: { l: string; th: string }) => {
      localStorage.setItem('greetwell.locale', l)
      localStorage.setItem('greetwell.theme', th)
    }, { l: locale, th: theme })
    await open(page, '/app/team')
    await page.getByRole('tab').nth(4).click()
    await checkPage(page)
  })
}
