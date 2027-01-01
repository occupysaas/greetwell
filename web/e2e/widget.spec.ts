import { createHmac } from 'node:crypto'
import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'
import AxeBuilder from '@axe-core/playwright'
import { expect, test } from '@playwright/test'
import { checkPage, colleague, open } from './helpers'

test.describe.configure({ mode: 'serial' })

// The setting is one for everyone, so edits happen in one test and end as they began.
test('admin customizes website widget, sees audit entry, and resets cleanly', async ({ page, browser, baseURL }) => {
  await open(page, '/app/team')
  await page.getByRole('tab', { name: 'Widget' }).click()
  await expect(page.locator('[data-widget-summary]')).toContainText('Widget active')
  await expect(page.locator('[data-widget-snippet]')).toContainText('/widget/loader.js')
  await checkPage(page)

  // Dark mode and RTL Hebrew checks on admin Widget tab.
  await open(page, '/app/team', 'en', 'dark')
  await page.getByRole('tab', { name: 'Widget' }).click()
  await expect(page.locator('[data-widget-summary]')).toBeVisible()
  await checkPage(page)

  await open(page, '/app/team', 'he', 'light')
  await page.getByRole('tab', { name: 'ווידג׳ט' }).click()
  await expect(page.locator('[data-widget-summary]')).toBeVisible()
  await checkPage(page)

  // Non-administrator cannot open /app/team or read/write /api/greetwell/1/widget/settings.
  const member = await colleague(browser, baseURL!)
  const forbidden = await member.request.get('/api/greetwell/1/widget/settings')
  expect(forbidden.status()).toBe(403)
  expect((await member.request.get('/api/greetwell/1/widget/secrets')).status()).toBe(403)
  await member.context().close()

  // Edit widget settings via modal, verify audit log, then restore defaults.
  await open(page, '/app/team')
  await page.getByRole('tab', { name: 'Widget' }).click()
  await page.getByRole('button', { name: 'Edit: Website widget' }).click()
  const form = page.getByRole('dialog', { name: 'Website widget' })
  // Invalid origin shows inline field validation instead of a generic server error.
  await form.getByLabel('Allowed websites').fill('https://shop.example.com/path')
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('Enter up to 50 origins like https://example.com without paths or wildcards.')).toBeVisible()
  await form.getByLabel('Allowed websites').fill('')

  await form.getByLabel('Heading').fill('Customer Care')
  await form.getByLabel('Corner').selectOption('left')
  await form.getByLabel('Read window.intercomSettings').check()
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form).toHaveCount(0)
  await expect(page.locator('[data-widget-summary]')).toContainText('Bottom left')
  await expect(page.locator('[data-widget-summary]')).toContainText('#1a56db')
  await expect(page.locator('[data-widget-snippet]')).toContainText('data-compat="intercom"')

  await page.getByRole('tab', { name: 'Log' }).click()
  const widgetEntry = page.getByRole('list', { name: 'Log' }).locator('[data-action="widget_changed"]').first()
  await expect(widgetEntry).toContainText('Website widget settings changed')

  // Restore defaults so other tests see clean state.
  await page.getByRole('tab', { name: 'Widget' }).click()
  await page.getByRole('button', { name: 'Edit: Website widget' }).click()
  await form.getByLabel('Heading').fill('Support')
  await form.getByLabel('Corner').selectOption('right')
  await form.getByLabel('Read window.intercomSettings').uncheck()
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form).toHaveCount(0)
})

test('admin sees each widget signing secret once and can delete it', async ({ page }) => {
  await open(page, '/app/team')
  const widget = page.getByRole('tab', { name: 'Widget' })
  await widget.click()
  const create = page.getByRole('button', { name: 'Create secret' })
  const dialog = page.getByRole('dialog')
  const list = page.getByRole('list', { name: 'Signed-in users' })
  await expect(create).toBeEnabled()
  for (let count = 1; count <= 2; count++) {
    await create.click()
    await dialog.getByRole('button', { name: 'Create secret' }).click()
    await expect(dialog.locator('code')).toBeVisible()
    expect(await dialog.locator('code').evaluate(el => /^[A-Za-z0-9_-]{43}$/.test(el.textContent!))).toBe(true)
    // Keep the test secret off the system clipboard. The first attempt fails.
    await page.evaluate(() => {
      let refused = true
      navigator.clipboard.writeText = async text => {
        if (refused) {
          refused = false
          throw new Error()
        }
        if (text !== document.querySelector('dialog[open] code')?.textContent) throw new Error()
      }
    })
    const copy = dialog.getByRole('button', { name: 'Copy secret' })
    await copy.click()
    await expect(dialog.getByRole('alert')).toBeVisible()
    await copy.click()
    await expect(dialog.getByRole('button', { name: 'Copied' })).toBeVisible()
    await expect(dialog.getByRole('alert')).toHaveCount(0)
    await expect(dialog.getByRole('link')).toHaveAttribute('href', 'https://github.com/occupysaas/greetwell/blob/main/docs/widget-identity.md')
    await page.mouse.click(1, 1)
    await page.keyboard.press('Escape')
    await dialog.getByRole('button', { name: 'Close' }).click()
    await expect(dialog).toHaveCount(0)
    await expect(list.getByRole('listitem')).toHaveCount(count)
    await expect(page.getByText(/^[A-Za-z0-9_-]{43}$/)).toHaveCount(0)
  }
  const row = list.getByRole('listitem').first()
  await expect(row.getByText(/Created on /)).toBeVisible()
  await expect(row.getByText('Never used')).toBeVisible()
  await expect(page.getByText('You can have two secrets at a time. Delete one to create another.')).toBeVisible()
  await expect(create).toBeDisabled()
  await checkPage(page)
  await page.reload()
  await widget.click()
  await expect(list.getByRole('listitem')).toHaveCount(2)
  await expect(create).toBeDisabled()
  await expect(page.getByText(/^[A-Za-z0-9_-]{43}$/)).toHaveCount(0)

  await open(page, '/app/team', 'he')
  await page.getByRole('tab', { name: 'ווידג׳ט' }).click()
  await expect(page.getByRole('list', { name: 'משתמשים מחוברים' }).getByRole('listitem')).toHaveCount(2)
  await checkPage(page)
  await open(page, '/app/team', 'en', 'dark')
  await widget.click()
  await expect(list.getByRole('listitem')).toHaveCount(2)
  await expect(create).toBeDisabled()
  await checkPage(page)
  for (let count = 1; count >= 0; count--) {
    await list.getByRole('button', { name: /Delete/ }).first().click()
    await expect(dialog).toContainText('Tokens signed with this secret will stop working immediately.')
    await dialog.getByRole('button', { name: 'Delete' }).click()
    await expect(list.getByRole('listitem')).toHaveCount(count)
    await expect(create).toBeEnabled()
  }
  await page.getByRole('tab', { name: 'Log' }).click()
  await expect(page.locator('[data-action="widget_secret_created"]').first()).toContainText('Widget signing secret created')
  await expect(page.locator('[data-action="widget_secret_deleted"]').first()).toContainText('Widget signing secret deleted')
})

test('embedded widget isolates hostile host CSS, supports keyboard, RTL Hebrew, intercomSettings & axe-core', async ({ page, baseURL }) => {
  // Serve a real cross-origin host page on an ephemeral loopback port so Chromium
  // exercises genuine cross-origin script loading & CORS /widget/config.
  const hostHtml = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Host Demo Site</title>
  <style>
    * { font-family: "Comic Sans MS", serif !important; color: #ff00ff !important; letter-spacing: 8px !important; }
    button { background: #00ff00 !important; width: 4px !important; height: 4px !important; }
    h1 { color: #111111 !important; letter-spacing: normal !important; }
    body { margin: 24px; background: #ffffff; }
  </style>
</head>
<body>
  <main>
    <h1>Host Website</h1>
    <p>Paragraph with host styles.</p>
    <button id="custom-help" type="button" style="width:auto!important;height:auto!important;padding:8px 14px;background:#111!important;color:#fff!important">Custom Help</button>
  </main>
  <script>
    window.intercomSettings = {
      app_id: "host_demo_1",
      alignment: "right",
      horizontal_padding: 24,
      vertical_padding: 24,
      custom_launcher_selector: "#custom-help",
      language_override: "he"
    };
  </script>
  <script src="${baseURL}/widget/loader.js" data-compat="intercom" async></script>
</body>
</html>`
  const hostServer = createServer((_req, res) => {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' })
    res.end(hostHtml)
  })
  await new Promise<void>((resolve) => hostServer.listen(0, '127.0.0.1', resolve))
  const hostOrigin = `http://127.0.0.1:${(hostServer.address() as AddressInfo).port}`

  try {
    await page.goto(`${hostOrigin}/`)
    const host = page.locator('#greetwell-widget-root')
    await host.waitFor({ state: 'attached', timeout: 10000 })

    // Verify Shadow DOM style isolation: launcher keeps 56x56 size despite host `button { width: 4px !important }`.
    const launcher = host.locator('.gw-launcher')
    await expect(launcher).toBeVisible()
    const box = await launcher.boundingBox()
    expect(box).not.toBeNull()
    expect(box!.width).toBeGreaterThanOrEqual(48)
    expect(box!.height).toBeGreaterThanOrEqual(48)

    // Verify Hebrew RTL applied from sanitized window.intercomSettings.language_override.
    await expect(host.locator('.gw-root')).toHaveAttribute('dir', 'rtl')

    // Open via keyboard, verify dialog + axe-core + zero horizontal overflow, close with Escape.
    await launcher.focus()
    await page.keyboard.press('Enter')
    const dialog = host.locator('.gw-panel')
    await expect(dialog).toBeVisible()
    await expect(dialog).toHaveAttribute('role', 'dialog')
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0)

    const axe = await new AxeBuilder({ page }).include('#greetwell-widget-root').analyze()
    expect(axe.violations).toEqual([])

    await page.keyboard.press('Escape')
    await expect(dialog).toBeHidden()

    // Verify custom_launcher_selector opens the widget too.
    await page.locator('#custom-help').click()
    await expect(dialog).toBeVisible()

    // Restrict allowed_origins to a different site and verify fail-closed in real Chromium (CORS blocks /widget/config -> widget does NOT mount).
    const origCfg = await (await page.request.get(`${baseURL}/api/greetwell/1/widget/settings`)).json()
    try {
      const putRes = await page.request.put(`${baseURL}/api/greetwell/1/widget/settings`, {
        data: { ...origCfg, allowed_origins: ['https://only-trusted.example.com'] },
      })
      expect(putRes.ok()).toBe(true)

      await page.goto(`${hostOrigin}/`)
      // Wait for loader -> widget -> blocked /widget/config fetch to settle.
      await page.waitForTimeout(1500)
      await expect(page.locator('#greetwell-widget-root')).toHaveCount(0)
    } finally {
      await page.request.put(`${baseURL}/api/greetwell/1/widget/settings`, { data: origCfg })
    }
  } finally {
    hostServer.close()
  }
})

test('a signed-in visitor leaves no identity on the host after shutdown', async ({ page, request, baseURL }) => {
  const secrets = '/api/greetwell/1/widget/secrets'
  const created = await request.post(secrets)
  expect(created.status()).toBe(201)
  const { id, secret } = await created.json()
  const encode = (value: object) => Buffer.from(JSON.stringify(value)).toString('base64url')
  const claims = { user_id: 'widget-demo', exp: Math.floor(Date.now() / 1000) + 3600 }
  const body = encode({ alg: 'HS256' }) + '.' + encode(claims)
  const token = body + '.' + createHmac('sha256', secret).update(body).digest('base64url')
  const host = createServer((req, res) => {
    res.setHeader('Cache-Control', 'no-store')
    if (req.url === '/token') return res.end(token)
    res.setHeader('Content-Type', 'text/html')
    res.end(`<script>window.greetwellSettings = {
      userJwt: () => fetch('/token').then(r => r.text())
    }</script><script src="${baseURL}/widget/loader.js"></script>`)
  })
  try {
    await new Promise<void>(resolve => host.listen(0, '127.0.0.1', resolve))
    const origin = `http://127.0.0.1:${(host.address() as AddressInfo).port}`
    await page.context().clearCookies()
    await page.goto(origin)
    const launcher = page.locator('.gw-launcher')
    const visitor = baseURL + '/widget/visitor'
    const reply = page.waitForResponse(r => r.url() === visitor && r.request().method() === 'GET', { timeout: 10000 })
    await launcher.click()
    expect(await (await reply).json()).toMatchObject({ kind: 'user', contact: false })
    const requests: string[] = []
    page.on('request', r => requests.push(r.url()))
    await page.evaluate(() => {
      const w = window as Window & { Greetwell?: (cmd: string) => void; greetwellSettings?: unknown }
      delete w.greetwellSettings
      w.Greetwell!('shutdown')
      w.Greetwell!('show')
    })
    await expect(page.getByRole('dialog')).toBeVisible()
    expect(await page.evaluate(() => localStorage.length + sessionStorage.length)).toBe(0)
    expect((await page.context().cookies(origin)).length).toBe(0)
    expect(requests).not.toContain(origin + '/token')
    expect(requests).not.toContain(visitor)
  } finally {
    host.close()
    expect((await request.delete(secrets + '/' + id)).ok()).toBe(true)
  }
})
