// Fills an empty Greetwell with a made-up bike shop, and takes the pictures of README.md.
// scripts/screenshots.sh starts it.
import { execFileSync } from 'node:child_process'
import { chromium } from '@playwright/test'

const [site, folder] = process.argv.slice(2)
const own = '/api/greetwell/1'
const browser = await chromium.launch()
const signedIn = await browser.newContext({ baseURL: site })
async function send(method, path, data) {
  const reply = await signedIn.request.fetch(path, { method, data })
  if (!reply.ok()) throw new Error(`${method} ${path}: ${reply.status()} ${await reply.text()}`)
  return reply.status() === 204 ? undefined : reply.json()
}
await send('POST', `${own}/session`, { email: 'ada@example.com', password: process.env.PASSWORD })

const [ada, mei, jonas] = ['1', '2', '3']
const team = async (name, members) => (await send('POST', `${own}/teams`, { name, distribution: 'manual', members })).id
const desk = await team('Front desk', [ada, mei])
const workshop = await team('Workshop', [mei, jonas])
await send('PUT', `${own}/response-times/${desk}`, { zone: 'UTC', hours: [], holidays: [], firstReply: 240, nextReply: 480, closing: null })
await send('PUT', `${own}/response-times/${workshop}`, { zone: 'UTC', hours: [], holidays: [], firstReply: 1440, nextReply: 1440, closing: null })
await send('POST', `${own}/saved-replies`, { name: 'Opening hours', text: 'We are open from Monday to Saturday, 9 to 6.', shared: true })

const now = Math.floor(Date.now() / 1000)
const person = async (data) => (await send('POST', '/contacts', { signed_up_at: now - 86400 * 200, last_seen_at: now - 600, ...data })).id
const rosa = await person({ email: 'rosa@example.com', name: 'Rosa Almeida', phone: '+15550142', external_id: 'customer-1041' })
const omar = await person({ email: 'omar@example.com', name: 'Omar Haddad' })
const noa = await person({ email: 'noa@example.com', name: 'Noa Levi' })
const tomasz = await person({ email: 'tomasz@example.com', name: 'Tomasz Zielinski' })
const lucia = await person({ email: 'lucia@example.com', name: 'Lucía Romero' })
const priya = await person({ email: 'priya@example.com', name: 'Priya Nair' })
const club = (await send('POST', `${own}/companies`, { companyId: 'lakeside', name: 'Lakeside Cycling Club', website: 'https://club.example.com' })).id
await send('POST', `/contacts/${rosa}/companies`, { id: club })
await send('POST', `/contacts/${rosa}/notes`, { body: 'Organises the spring tour of the club. Prefers a call in the morning.', admin_id: ada })

/** A conversation whose first message is some minutes old. `then` is what follows. */
async function talk(contact, minutes, body, to, then = []) {
  const { conversation_id: id } = await send('POST', '/conversations', { from: { type: 'user', id: contact }, body, created_at: now - minutes * 60 })
  const part = (data) => send('POST', `/conversations/${id}/parts`, { type: 'admin', admin_id: ada, ...data })
  if (to.team) await part({ message_type: 'assignment', type: 'team', assignee_id: to.team })
  if (to.person) await part({ message_type: 'assignment', assignee_id: to.person })
  for (const [who, ago, text, note] of then) {
    const author = who === contact ? { type: 'user', intercom_user_id: contact } : { type: 'admin', admin_id: who }
    await send('POST', `/conversations/${id}/reply`, { message_type: note ? 'note' : 'comment', ...author, body: text, created_at: now - ago * 60 })
  }
  return id
}
await talk(lucia, 190, 'Can I still change the size of the helmet in my order?', { team: desk })
await talk(tomasz, 170, 'The gears jump since the last service. Can someone look at it?', { team: workshop, person: jonas }, [[jonas, 150, 'Yes, bring it by any day before 5.'], [tomasz, 75, 'Great, I will come on Friday.']])
await talk(priya, 95, 'Do you have the Tourer 3 in green?', { team: desk, person: mei }, [[mei, 80, 'We get two next week. Shall I keep one for you?'], [priya, 42, 'Yes please!']])
const main = await talk(rosa, 64, 'Hello! We ordered 12 pairs of lights for the club, but only 10 came.', { team: desk, person: ada }, [
  [mei, 49, 'They are still here, on the shelf by the door. I can send them today.', true],
  [ada, 44, 'I am sorry about that, Rosa. The other two go out today and arrive on Thursday.'],
  [rosa, 12, 'Wonderful, that is in time for our tour. Thank you!'],
])
await talk(omar, 28, 'My invoice has the old address. Can you change it?', { person: ada })
await talk(noa, 6, 'Is the shop open on Sunday?', {})
await send('PUT', `/conversations/${main}`, { title: 'Two pairs of lights are missing' })

// The API can't write that something was assigned earlier. It happened a minute after the question.
execFileSync('docker', ['exec', 'greetwell-test-db', 'psql', '-qU', 'postgres', process.env.DATABASE, '-c', `UPDATE conversation_parts p SET created_at = s.created_at + interval '1 minute'
  FROM conversation_parts s WHERE s.conversation_id = p.conversation_id AND s.kind = 'source' AND p.kind = 'assignment'`])

// It is always about half past two in the pictures.
const offset = new Date().getUTCHours() - 14
const timezoneId = `Etc/GMT${offset < 0 ? offset : `+${offset}`}`
async function picture(file, { path, locale = 'en', theme = 'light', width = 1280, height = 800, zone = timezoneId, before }) {
  const context = await browser.newContext({ baseURL: site, storageState: await signedIn.storageState(), viewport: { width, height }, deviceScaleFactor: width < 500 ? 2 : 1.5, locale, timezoneId: zone, reducedMotion: 'reduce' })
  await context.addInitScript(([l, t]) => {
    localStorage.setItem('greetwell.locale', l)
    localStorage.setItem('greetwell.theme', t)
  }, [locale, theme])
  const page = await context.newPage()
  await page.goto(path)
  await page.locator('h1').first().waitFor()
  await before?.(page)
  await page.evaluate(() => document.fonts.ready)
  await page.waitForTimeout(700)
  await page.evaluate(() => document.activeElement?.blur())
  await page.screenshot({ path: `${folder}/${file}.png` })
  await context.close()
}
const rows = (page) => page.locator('main li:has([data-conversation])').nth(5).waitFor()
const inbox = '/app/inbox?assignee=any'
await picture('inbox-light', { path: inbox, before: rows })
await picture('inbox-dark', { path: inbox, theme: 'dark', before: rows })
await picture('conversation', { path: `${inbox}&conversation=${main}`, height: 830, before: async (page) => {
  await page.getByText('in time for our tour').last().waitFor()
  await page.waitForTimeout(500)
  await page.getByRole('dialog').evaluate((dialog) => [dialog, ...dialog.querySelectorAll('*')].forEach((e) => { e.scrollTop = 0 }))
} })
await picture('contact', { path: `/app/contacts?contact=${rosa}`, height: 830, before: (page) => page.getByRole('dialog').getByText('Lakeside Cycling Club').first().waitFor() })
await picture('inbox-hebrew-phone', { path: inbox, locale: 'he', width: 390, height: 780, before: rows })

// Two months of closed conversations for the reports, after the pictures of the inbox. The
// numbers go up and down in the same way each time, with fewer at weekends.
execFileSync('docker', ['exec', 'greetwell-test-db', 'psql', '-qU', 'postgres', '-v', 'ON_ERROR_STOP=1', process.env.DATABASE, '-c', `
  WITH days AS (SELECT d, date_trunc('day', now(), 'UTC') - d * interval '1 day' AS day FROM generate_series(1, 59) d),
  begun AS (
    INSERT INTO conversations (delivered_as, state, read, team, created_at, active_at)
    SELECT 'customer_initiated', 'closed', true, CASE WHEN n % 3 = 0 THEN ${workshop} ELSE ${desk} END, at, at + interval '6 hours'
    FROM days, generate_series(1, CASE WHEN extract(isodow FROM day) > 5 THEN 1 + d % 2 ELSE 4 + d * 7 % 5 - d / 20 END) n, LATERAL (SELECT day + interval '9 hours' + n * interval '47 minutes' AS at) t
    RETURNING id, created_at),
  known AS (INSERT INTO conversation_contacts (conversation_id, contact_id) SELECT id, '${noa}' FROM begun)
  INSERT INTO conversation_parts (conversation_id, kind, public, author_type, contact_id, admin, body, body_text, state, created_at)
  SELECT b.id, s.kind, s.kind <> 'close', s.author, CASE WHEN s.author = 'user' THEN '${noa}' END, CASE WHEN s.author = 'admin' THEN 1 + b.id % 3 END, s.body, s.body, CASE WHEN s.kind = 'close' THEN 'closed' ELSE 'open' END, b.created_at + s.after * interval '1 minute'
  FROM begun b, LATERAL (VALUES (1, 'source', 'user', 'A question', 0), (2, 'comment', 'admin', 'An answer', 12 + b.id * 17 % 90), (3, 'close', 'admin', '', 150 + b.id * 31 % 400)) s (n, kind, author, body, after)
  ORDER BY b.id, s.n`])
await picture('reports', { path: '/app/reports', height: 1024, zone: 'Europe/Berlin', before: (page) => page.locator('[data-report] figure svg[role=img]').waitFor() })
await browser.close()
