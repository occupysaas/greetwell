import { expect, test } from '@playwright/test'
import { checkPage, open } from './helpers'
import { password } from './setup'

const signedOut = { cookies: [], origins: [] }

for (const [locale, theme] of [['en', 'dark'], ['de', 'light'], ['he', 'dark'], ['he', 'light']] as const) {
  for (const path of ['/app/', '/app/account', '/app/no/such/page']) {
    test(`${path} in ${locale}, ${theme}`, async ({ page }) => {
      await open(page, path, locale, theme)
      await expect(page.locator('main p, main dl').first()).toBeVisible()
      await checkPage(page)
    })
  }
  test.describe(() => {
    test.use({ storageState: signedOut })
    test(`signing in, in ${locale}, ${theme}`, async ({ page }) => {
      await open(page, '/app/sign-in', locale, theme)
      const button = page.locator('#sign-in button')
      const [input, submit] = [await page.locator('#sign-in input').last().boundingBox(), await button.boundingBox()]
      expect(submit!.y - input!.y - input!.height, 'space above the button').toBeGreaterThanOrEqual(16)
      await button.click()
      await expect(page.locator('input[aria-invalid=true]')).toHaveCount(2)
      await checkPage(page)
    })
  })
}

test.describe('someone who is signed out', () => {
  test.use({ storageState: signedOut })
  test('signs in, comes back to the page, and signs out', async ({ page }) => {
    await open(page, '/app/account?x=1')
    await expect(page).toHaveURL(/\/app\/sign-in\?to=/)
    await page.getByLabel('Email address').fill(process.env.E2E_EMAIL!)
    await page.getByLabel('Password').fill('wrong')
    await page.getByRole('button', { name: 'Sign in', exact: true }).click()
    await expect(page.getByText('The email address or password is wrong.')).toBeVisible()
    await page.getByLabel('Password').fill(password)
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/app\/account\?x=1$/)
    await expect(page.getByText('Ada Bello')).toBeVisible()
    await page.getByRole('button', { name: 'Sign out' }).click()
    await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
    await page.goto('/app/')
    await expect(page).toHaveURL(/\/app\/sign-in$/)
  })
})

test.describe('single sign-on', () => {
  test.use({ storageState: signedOut })
  test('comes back to the page that was asked for', async ({ page }) => {
    await page.route('**/api/greetwell/1/sign-in', (route) => route.fulfill({ json: { singleSignOn: true, name: 'Example ID' } }))
    await open(page, '/app/account?x=1')
    await expect(page.getByRole('link', { name: 'Example ID' })).toHaveAttribute('href', '/api/greetwell/1/oidc/start?return=%2Fapp%2Faccount%3Fx%3D1')
  })
})

test('the language and theme stay chosen', async ({ page }) => {
  await page.goto('/app/')
  await page.getByRole('button', { name: 'Theme' }).click()
  await page.getByRole('menuitemradio', { name: 'Dark' }).click()
  await page.getByRole('button', { name: 'Language' }).click()
  await page.getByRole('menuitemradio', { name: 'Deutsch' }).click()
  await expect(page.locator('html')).toHaveAttribute('lang', 'de')
  await page.reload()
  await expect(page.locator('html')).toHaveAttribute('lang', 'de')
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
})

test('only the X and Escape close the menu of a phone', async ({ page, isMobile }) => {
  test.skip(!isMobile, 'a wide window always shows the menu')
  await open(page, '/app/account')
  const dialog = page.locator('dialog[open]')
  const show = () => page.getByRole('button', { name: 'Open the main menu' }).click()
  await show()
  await expect(dialog).toBeVisible()
  await checkPage(page)
  await page.mouse.click(page.viewportSize()!.width - 5, 300)
  await expect(dialog).toBeVisible()
  await dialog.getByRole('button', { name: 'Close' }).click()
  await expect(dialog).toHaveCount(0)
  await show()
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await show()
  await dialog.getByRole('link', { name: 'Home' }).click()
  await expect(page.getByRole('heading', { name: 'Welcome to Greetwell' })).toBeVisible()
  await expect(dialog).toHaveCount(0)
})

test('the address without a path leads to the app, and other addresses are not pages', async ({ page }) => {
  await page.goto('/')
  await expect(page).toHaveURL(/\/app\/$/)
  await expect(page.getByRole('heading', { name: 'Welcome to Greetwell' })).toBeVisible()
  const reply = await page.request.get('/nothing')
  expect(reply.status()).toBe(404)
  expect(reply.headers()['content-type']).toContain('application/json')
})

test.describe('with a wide font of the computer', () => {
  test.use({ bypassCSP: true })
  test('the header fits into 320 pixels', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 800 })
    await open(page, '/app/', 'he')
    // Hebrew has the font of the computer. Some have a wide one.
    await page.addStyleTag({ content: 'html:lang(he) { font-family: "DejaVu Sans", Verdana, sans-serif !important }' })
    expect(await page.getByRole('banner').evaluate((header) => [...header.querySelectorAll('a, button')].every((e) => {
      const { left, right } = e.getBoundingClientRect()
      return left >= 0 && right <= 320
    }))).toBe(true)
  })
})
