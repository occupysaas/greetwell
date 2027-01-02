import { createHmac } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Locator, type Page } from '@playwright/test'
import { add, checkPage, colleague, open, unique } from './helpers'

// Keep chat in this file so changes to shared widget settings finish before it starts.
test.describe('Widget settings and identity', () => {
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
})

test.describe('Website chat', () => {
  let origin: string
  const host = createServer()
  test.beforeAll(async ({ baseURL }) => {
    host.on('request', (req, res) => {
      const language = req.url === '/he' ? 'he' : 'en'
      if (req.url === '/strict') res.setHeader('Content-Security-Policy', "img-src 'none'; require-trusted-types-for 'script'")
      res.setHeader('Content-Type', 'text/html; charset=utf-8')
      res.end(`<!doctype html><html lang="${language}"><title>Shop</title>
        <meta name="viewport" content="width=device-width, initial-scale=1">
        <main><h1>Shop</h1></main>
        <script>window.greetwellSettings = { language: "${language}" }</script>
        <script src="${baseURL}/widget/loader.js"></script></html>`)
    })
    await new Promise<void>(resolve => host.listen(0, '127.0.0.1', resolve))
    origin = `http://127.0.0.1:${(host.address() as AddressInfo).port}`
  })
  test.afterAll(() => { host.close() })

  // Tab through the controls so a broken tab order can't pass by forcing focus.
  async function reach(page: Page, target: Locator) {
    await expect(target).toBeVisible()
    for (let i = 0; i < 15; i++) {
      if (await target.evaluate(el => el.matches(':focus'))) return
      await page.keyboard.press('Tab')
    }
    await expect(target).toBeFocused()
  }

  async function activate(page: Page, target: Locator) {
    await reach(page, target)
    await page.keyboard.press('Enter')
  }

  async function start(page: Page, path = '/') {
    await page.context().clearCookies()
    await page.goto(origin + path)
    await activate(page, page.locator('.gw-launcher'))
    await reach(page, page.getByRole('textbox'))
  }

  async function write(page: Page, question: string) {
    const sent = page.waitForResponse(r => r.url().endsWith('/widget/chats') && r.request().method() === 'POST')
    await page.keyboard.type(question)
    await page.keyboard.press('Enter')
    const { chat } = await (await sent).json()
    await expect(page.getByText(question)).toBeVisible()
    return chat.id as string
  }

  async function inbox(page: Page, id: string, question: string) {
    await open(page, '/app/inbox?assignee=any&conversation=' + id)
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByText(question)).toBeVisible()
    return dialog
  }

  test('a refused program leaves the first message ready to send without it', async ({ page }) => {
    await start(page)
    const text = 'Can you help with this order?'
    const field = page.getByRole('textbox')
    await field.fill(text)
    await page.locator('input[type=file]').setInputFiles({ name: 'order.exe', mimeType: 'application/octet-stream', buffer: Buffer.from('order') })
    await field.press('Enter')
    await expect(page.getByText('order.exe — Programs can’t be sent. Put it in a ZIP file if the team asked for it.')).toBeVisible()
    await expect(field).toHaveValue(text)
    const sent = page.waitForResponse(r => r.url().endsWith('/widget/chats') && r.request().method() === 'POST')
    await field.press('Enter')
    expect((await sent).ok()).toBe(true)
    await expect(page.getByText(text, { exact: true })).toBeVisible()
  })

  // All visitor writes are in this file. Keep them sequential on the shared network.
  for (const language of ['en', 'he']) {
    test('a visitor follows a repair without seeing the linked ticket in ' + language, async ({ page, browser, baseURL }) => {
      const he = language === 'he'
      const repair = 'תיקון אופניים Bicycle repair ' + unique()
      const batch = 'Faulty batch ' + unique()
      const teammate = await (await browser.newContext({ baseURL, storageState: 'e2e/.session.json' })).newPage()
      const other = await colleague(browser, baseURL!)
      try {
        await add(teammate, '/api/greetwell/1/ticket-types', { name: repair, category: 'Customer' })
        await add(teammate, '/api/greetwell/1/ticket-types', { name: batch, category: 'Tracker' })
        await start(page, '/' + language)
        const question = 'My chain slips ' + unique()
        const path = '/app/inbox?assignee=any&conversation=' + await write(page, question)

        async function make(user: Page, action: string, type: string, title: string) {
          await open(user, path, language)
          const conversation = user.getByRole('dialog').first()
          await expect(conversation.getByText(question, { exact: true })).toBeVisible()
          await conversation.getByRole('button', { name: action, exact: true }).press('Enter')
          const form = user.getByRole('dialog', { name: action, exact: true })
          await form.getByRole('combobox').first().selectOption({ label: type })
          await user.keyboard.press('Tab')
          await expect(form.getByLabel(he ? 'כותרת' : 'Title')).toBeFocused()
          await user.keyboard.type(title)
          if (user === teammate) await checkPage(user)
          await form.locator('button[type=submit]').press('Enter')
          await expect(form).toHaveCount(0)
          return conversation
        }

        const conversation = await make(teammate, he ? 'הפיכה לפנייה' : 'Make a ticket', repair, 'Private estimate')
        const panel = conversation.locator('section').filter({ has: teammate.getByRole('heading', { name: repair }) }).last()
        const state = panel.getByLabel(he ? 'מצב' : 'State', { exact: true })
        await expect(state).toBeVisible()
        await checkPage(teammate)
        const reply = conversation.locator('form')
        const choice = reply.getByLabel(he ? 'מצב' : 'State', { exact: true })
        await choice.press('End')
        await choice.press('ArrowUp')
        await expect(choice.locator('option:checked')).toHaveText(he ? 'בהמתנה ללקוח' : 'Waiting on customer')
        await reply.locator('textarea').pressSequentially('Which model?')
        await reply.getByRole('button', { name: he ? 'שליחת תשובה' : 'Send reply', exact: true }).press('Enter')

        const ticket = page.locator('.gw-ticket')
        await expect(page.getByText('Which model?', { exact: true })).toBeVisible()
        await expect(ticket).toContainText(repair)
        await expect(ticket).toContainText(he ? 'ממתינים לתשובתך' : 'Waiting on you')
        await reach(page, page.getByRole('textbox'))
        await page.keyboard.type('City bike')
        await page.keyboard.press('Enter')
        await expect(state.locator('option:checked')).toHaveText(he ? 'בטיפול' : 'In progress')
        await state.press('End')
        const resolved = he ? 'נפתר' : 'Resolved'
        await expect(ticket).toContainText(resolved)

        const linked = await make(other, he ? 'פנייה פנימית חדשה' : 'New internal ticket', batch, 'Private recall')
        await expect(linked.getByRole('link', { name: batch })).toBeVisible()
        // Fetch the chat and the list again after the link has been saved. The widget stays open.
        await page.reload()
        const chat = page.getByRole('dialog')
        await expect(page.locator('.gw-state').last()).toHaveText(resolved)
        await expect(chat).not.toContainText(batch)
        await expect(chat).not.toContainText('Private')
        await checkPage(page)
        await activate(page, page.getByRole('button', { name: he ? 'חזרה' : 'Back', exact: true }))
        await expect(page.getByRole('button', { name: new RegExp(repair) })).toContainText(resolved)
        await expect(ticket).toHaveCount(1)
        await expect(chat).not.toContainText(batch)
        await expect(chat).not.toContainText('Private')
        await checkPage(page)
      } finally {
        await other.context().close()
        await teammate.context().close()
      }
    })
  }

  for (const language of ['en', 'he']) {
    test('a teammate blocks a network and an administrator lifts it in ' + language, async ({ page, browser, baseURL, request }) => {
      const he = language === 'he'
      await start(page)
      const id = await write(page, 'Question ' + unique())
      const conversation = await (await request.get('/conversations/' + id)).json()
      const contact = conversation.contacts.contacts[0].id
      const member = await colleague(browser, baseURL!)
      const admin = await (await browser.newContext({ baseURL, storageState: 'e2e/.session.json' })).newPage()
      const visitor = await (await browser.newContext({ storageState: { cookies: [], origins: [] } })).newPage()
      try {
        await open(member, '/app/contacts?contact=' + contact, language)
        await activate(member, member.getByRole('button', { name: he ? 'פעולות נוספות' : 'More actions' }))
        await member.keyboard.press('ArrowDown')
        const block = he ? 'חסימה' : 'Block'
        await expect(member.getByRole('menuitem', { name: block, exact: true })).toBeFocused()
        await member.keyboard.press('Enter')
        const dialog = member.getByRole('dialog', { name: block, exact: true })
        const network = dialog.getByRole('checkbox')
        await reach(member, network)
        await expect(network).not.toBeChecked()
        await member.keyboard.press('Space')
        await expect(network).toBeChecked()
        await checkPage(member)
        await activate(member, dialog.getByRole('button', { name: block, exact: true }))
        await expect(dialog).toBeHidden()

        await start(visitor)
        const refused = visitor.waitForResponse(r => r.url().endsWith('/widget/visitor') && r.request().method() === 'POST')
        await visitor.keyboard.type('Another question')
        await visitor.keyboard.press('Enter')
        const response = await refused
        expect(response.status()).toBe(403)
        expect(await response.json()).toMatchObject({ error: { message: 'blocked' } })
        await expect(visitor.getByText('Chat is unavailable.')).toBeVisible()

        await open(admin, '/app/team', language)
        await admin.getByRole('tab', { name: he ? 'ווידג׳ט' : 'Widget' }).click()
        const lift = he ? 'הסרת החסימה' : 'Lift'
        const list = admin.getByRole('list', { name: he ? 'רשתות חסומות' : 'Blocked networks' })
        await expect(list.getByRole('link')).toHaveAttribute('href', '/app/contacts?contact=' + contact)
        await checkPage(admin)
        await list.getByRole('button', { name: lift }).press('Enter')
        await activate(admin, admin.getByRole('dialog').getByRole('button', { name: lift }))
        await expect(admin.getByText(he ? 'אין רשתות חסומות.' : 'No network is blocked.')).toBeVisible()
        await start(visitor)
        await write(visitor, 'Another question')
      } finally {
        // Unblocking the contact also removes its network block if lifting failed.
        expect((await request.delete('/api/greetwell/1/contacts/' + contact + '/block')).ok()).toBe(true)
        await Promise.all([member.context().close(), admin.context().close(), visitor.context().close()])
      }
    })
  }

  test('a visitor chats by keyboard, returns and forgets this device', async ({ page, context, browser, baseURL }) => {
    const teammate = await browser.newPage({ baseURL, storageState: 'e2e/.session.json' })
    const question = 'Where is order ' + unique()
    await start(page)
    const dialog = await inbox(teammate, await write(page, question), question)
    const chat = page.getByRole('dialog')
    const typing = chat.locator('.gw-typing')
    // Catch even a typing indicator that disappears when the note is saved.
    await typing.evaluate(el => {
      new MutationObserver(() => {
        if (el.textContent) el.setAttribute('data-observed', 'true')
      }).observe(el, { childList: true })
    })
    await dialog.getByRole('button', { name: 'Note', exact: true }).click()
    await dialog.getByLabel('Your note').fill('Internal reference')
    await dialog.getByRole('button', { name: 'Add note' }).click()
    await expect(dialog.locator('[data-part=note]')).toContainText('Internal reference')
    await expect(typing).not.toHaveAttribute('data-observed', 'true')
    await expect(typing).toBeEmpty()
    await expect(chat).not.toContainText('Internal reference')

    await dialog.getByLabel('Your reply').fill('It arrives today')
    await expect(typing).toContainText('Ada Bello is typing')
    await dialog.locator('input[type=file]').setInputFiles({ name: 'order.txt', mimeType: 'text/plain', buffer: Buffer.from(question) })
    await dialog.getByRole('button', { name: 'Send reply' }).click()
    await expect(chat.getByText('It arrives today', { exact: true })).toBeVisible()
    await expect(typing).toBeEmpty()
    const download = page.waitForEvent('download')
    await activate(page, chat.getByRole('button', { name: /order.txt/ }))
    const file = await download
    expect(file.suggestedFilename()).toBe('order.txt')
    expect(await readFile(await file.path(), 'utf8')).toBe(question)
    await teammate.close()

    await page.goto(origin + '/orders')
    await expect(chat.getByText('It arrives today', { exact: true })).toBeVisible()
    await expect(chat).not.toContainText('Internal reference')
    await page.close()
    const later = await context.newPage()
    await later.goto(origin)
    await activate(later, later.locator('.gw-launcher'))
    await activate(later, later.getByRole('button', { name: /It arrives today/ }))
    await expect(later.getByText(question)).toBeVisible()
    await activate(later, later.getByRole('button', { name: 'Back' }))
    const forget = later.getByRole('button', { name: 'Forget this device' })
    await activate(later, forget)
    await expect(later.getByText(/The team keeps/)).toBeVisible()
    const revoked = later.waitForResponse(r => r.url().endsWith('/widget/visitor') && r.request().method() === 'DELETE')
    await activate(later, forget)
    expect((await revoked).ok()).toBe(true)
    await expect(later.getByRole('textbox')).toBeVisible()
    await later.reload()
    await activate(later, later.locator('.gw-launcher'))
    await expect(later.getByRole('textbox')).toBeVisible()
    await expect(later.getByText(question)).toHaveCount(0)
    await expect(forget).toHaveCount(0)
  })

  for (const language of ['en', 'he']) {
    test('writing, conversation and past chats are accessible in ' + language, async ({ page }) => {
      await start(page, '/' + language)
      await expect(page.locator('.gw-root')).toHaveAttribute('dir', language === 'he' ? 'rtl' : 'ltr')
      await page.keyboard.type('A draft')
      await checkPage(page)
      await page.keyboard.press('Control+a')
      await write(page, 'A question')
      const back = page.getByRole('button', { name: language === 'he' ? 'חזרה' : 'Back' })
      await expect(back).toBeVisible()
      await checkPage(page)
      await activate(page, back)
      await expect(page.getByRole('button', { name: 'A question' })).toBeVisible()
      await checkPage(page)
    })
  }

  test('Trusted Types and blocked pictures leave the answer and file name usable', async ({ page, browser, baseURL }) => {
    const errors: string[] = []
    page.on('pageerror', error => errors.push(error.message))
    await start(page, '/strict')
    const teammate = await browser.newPage({ baseURL, storageState: 'e2e/.session.json' })
    const question = 'Which label ' + unique()
    const dialog = await inbox(teammate, await write(page, question), question)
    await dialog.getByLabel('Your reply').fill('Use this label')
    const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64')
    await dialog.locator('input[type=file]').setInputFiles({ name: 'label.png', mimeType: 'image/png', buffer: png })
    await dialog.getByRole('button', { name: 'Send reply' }).click()
    await expect(page.getByText('Use this label', { exact: true })).toBeVisible()
    await expect(page.getByText('Ada Bello', { exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: /label.png/ })).toBeVisible()
    expect(errors).toEqual([])
    await teammate.close()
  })
})
