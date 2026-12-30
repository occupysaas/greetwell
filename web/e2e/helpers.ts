import AxeBuilder from '@axe-core/playwright'
import { execFileSync } from 'node:child_process'
import { expect, type Browser, type Page } from '@playwright/test'
import { misaligned } from './alignment'
import { password } from './setup'

/** Opens a page with a language and theme already chosen. */
export async function open(page: Page, path: string, locale = 'en', theme = 'light') {
  await page.addInitScript(([l, t]) => {
    localStorage.setItem('greetwell.locale', l!)
    localStorage.setItem('greetwell.theme', t!)
  }, [locale, theme])
  await page.goto(path)
  await page.locator('h1').first().waitFor()
  await page.evaluate(() => document.fonts.ready)
}

/** Checks accessibility, alignment, and that nothing is wider than the window. */
export async function checkPage(page: Page) {
  expect(await misaligned(page)).toEqual([])
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0)
  // Not on by default: targets of at least 24 by 24 pixels.
  const axe = new AxeBuilder({ page }).options({ rules: { 'target-size': { enabled: true } } })
  expect((await axe.analyze()).violations).toEqual([])
}

export const unique = () => Math.random().toString(36).slice(2, 10)
/** A colleague with a browser of their own. */
export async function colleague(browser: Browser, baseURL: string) {
  const email = `mei-${unique()}@example.com`
  execFileSync('../greetwell', ['add-user', '-email', email, '-name', 'Mei Tanaka'], { input: password })
  const context = await browser.newContext({ baseURL, storageState: { cookies: [], origins: [] } })
  expect((await context.request.post('/api/greetwell/1/session', { data: { email, password } })).ok()).toBe(true)
  return context.newPage()
}
export async function add(page: Page, path: string, data: object) {
  const reply = await page.request.post(path, { data })
  expect(reply.ok(), await reply.text()).toBe(true)
  return (await reply.json()).id as string
}
