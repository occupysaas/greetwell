// The made-up data that the mock server starts with: the support desk of a bicycle shop.
import type { components } from '../src/api/schema'

type Schemas = components['schemas']
export type Contact = Schemas['contact'] & { id: string }
export type Company = Schemas['company'] & { id: string }
export type Conversation = Schemas['conversation'] & { id: string; conversation_parts: { conversation_parts: Schemas['conversation_part'][] } }

export const ada: Schemas['User'] = { id: '0197f0a0000070008000000000000001', email: 'ada@example.com', name: 'Ada Bello', administrator: true, access: { conversations: 'all', permissions: ['write_conversations', 'delete_conversations', 'see_contacts', 'write_contacts', 'delete_contacts', 'write_shared_replies', 'export_contacts', 'see_teammate_numbers', 'write_help_center'] } }

const start = Date.UTC(2026, 11, 28, 9) / 1000
const minutes = (n: number) => start + n * 60
const admin = (id: number, name: string, job_title: string, team_ids: number[]) => ({
  type: 'admin', id: String(id), name, email: `${name.split(' ')[0]!.toLowerCase()}@example.com`, job_title,
  away_mode_enabled: false, away_mode_reassign: false, has_inbox_seat: true, team_ids, avatar: null,
})
export const admins = [admin(1, 'Ada Bello', 'Owner', [11]), admin(2, 'Mei Tanaka', 'Workshop lead', [12]), admin(3, 'Jonas Weber', 'Mechanic', [12])]

export const contactId = (n: number) => String(n).padStart(24, '0')
export function newContact(n: number, role: string, name: string | null, email: string, more: Partial<Contact> = {}): Contact {
  return {
    type: 'contact', id: contactId(n), external_id: null, workspace_id: 'greetwell', role, email, phone: null, name, owner_id: null,
    has_hard_bounced: false, marked_email_as_spam: false, unsubscribed_from_emails: false,
    created_at: start, updated_at: start, signed_up_at: null, last_seen_at: null, custom_attributes: {}, ...more,
  }
}
const contacts = () => [
  newContact(1, 'user', 'Rosa Almeida', 'rosa@example.com', { external_id: 'customer-1', owner_id: 1, signed_up_at: start, custom_attributes: { bicycle: 'Tourer 3' } }),
  newContact(2, 'user', 'Noa Levi', 'noa@example.com', { external_id: 'customer-2', signed_up_at: start }),
  newContact(3, 'user', 'Tomasz Zielinski', 'tomasz@example.com', { external_id: 'customer-3', signed_up_at: start }),
  newContact(4, 'lead', null, 'visitor@example.com'),
  // Maybe the same person as Rosa above.
  newContact(5, 'lead', 'Rosa', 'rosa@example.com', { phone: '+1 555 0100' }),
]
export function newCompany(id: string, company_id: string, name: string): Company {
  return { type: 'company', id, company_id, name, app_id: 'greetwell', created_at: start, updated_at: start, session_count: 0, user_count: 0, custom_attributes: {} }
}
const companies = () => [newCompany('501', 'hill-couriers', 'Hill Couriers'), newCompany('502', 'river-tours', 'River Tours')]

export type Note = Schemas['note'] & { id: string; contact: { type: string; id: string } }
export const newNote = (id: number, contact: string, body: string, created_at: number, author = admins[0]!): Note =>
  ({ type: 'note', id: String(id), created_at, contact: { type: 'contact', id: contact }, author, body: `<p>${body}</p>` })

export type Author = Schemas['conversation_part_author']
export const fromContact = (c: Contact): Author => ({ type: c.role, id: c.id, name: c.name, email: c.email })
export const fromAdmin = (id: string | undefined): Author => {
  const found = admins.find((a) => a.id === id) ?? admins[0]!
  return { type: 'admin', id: found.id, name: found.name, email: found.email }
}
export function newPart(id: number, part_type: string, body: string | null, author: Author, at: number): Schemas['conversation_part'] {
  return { type: 'conversation_part', id: String(id), part_type, body, created_at: at, updated_at: at, notified_at: at, assigned_to: null, author, attachments: [], external_id: null, redacted: false }
}
export function conversation(id: number, from: Contact, title: string, body: string, assignee: number | null, at: number, parts: Schemas['conversation_part'][], state: 'open' | 'closed' = 'open'): Conversation {
  return {
    type: 'conversation', id: String(id), title, created_at: minutes(at), updated_at: parts.at(-1)?.created_at ?? minutes(at),
    waiting_since: parts.length ? null : minutes(at), snoozed_until: null, open: state === 'open', state, read: parts.length > 0, priority: 'not_priority',
    admin_assignee_id: assignee, team_assignee_id: 12, tags: { type: 'tag.list', tags: [] },
    source: { type: 'conversation', id: `${id}0`, delivered_as: 'customer_initiated', subject: '', body: `<p>${body}</p>`, author: fromContact(from), attachments: [], url: null, redacted: false },
    contacts: { type: 'contact.list', contacts: [{ type: 'contact', id: from.id, external_id: from.external_id }] },
    conversation_parts: { type: 'conversation_part.list', conversation_parts: parts, total_count: parts.length },
  }
}
export type Mention = { conversation: string; part: string; person: string; name: string; seen: boolean }
/** What the inbox shows of a conversation. */
export function inboxItem(c: Conversation, contacts: Contact[], teams: { id: string; name?: string }[], mentions: Mention[], notices: Schemas['Notification'][], ticket: Schemas['InboxTicket'] | null = null): Schemas['InboxItem'] {
  const written = [{ ...c.source, part_type: 'source', created_at: c.created_at } as Schemas['conversation_part'], ...c.conversation_parts.conversation_parts].filter((p) => p.body)
  const last = written.at(-1)
  const [admin, team] = [admins.find((a) => a.id === String(c.admin_assignee_id)), teams.find((t) => t.id === String(c.team_assignee_id))]
  return {
    ticket, id: c.id, title: c.title ?? '', state: c.state!, read: !!c.read, activeAt: last?.created_at ?? c.created_at!, waitingSince: c.waiting_since ?? null, snoozedUntil: c.snoozed_until ?? null,
    assignee: admin ? { id: admin.id, name: admin.name } : null, team: team ? { id: team.id, name: team.name ?? '' } : null,
    contacts: contacts.filter((one) => c.contacts?.contacts?.some((l) => l.id === one.id)).map((one) => ({ id: one.id, name: one.name ?? null, email: one.email || null })),
    last: last ? { text: last.body!.replace(/<[^>]+>/g, ''), note: last.part_type === 'note', from: last.author?.type === 'admin' ? 'teammate' : 'customer', files: false } : null,
    mentioned: mentions.some((m) => m.conversation === c.id && m.person === '1' && !m.seen),
    notified: notices.some((n) => n.conversation === c.id && !n.read),
    mentions: mentions.filter((m) => m.conversation === c.id).map(({ part, name }) => ({ part, name })),
    goes: null,
    emailParts: [],
    // Around the clock, four hours for each reply.
    clocks: c.waiting_since ? [{ kind: 'next_reply', dueAt: c.waiting_since + 4 * 3600, missed: c.waiting_since + 4 * 3600 < Date.now() / 1000, paused: false, opensAt: null, result: null }] : [],
    tags: [],
  }
}
export const seed = () => {
  const people = contacts()
  return {
    user: ada as Schemas['User'] | null,
    tokens: [] as Schemas['Token'][],
    contacts: people,
    archived: new Set<string>(),
    blocked: new Set<string>(),
    networks: [] as Schemas['WidgetNetworks']['networks'],
    companies: companies(),
    /** Which contact is in which company. */
    links: [{ contact: contactId(1), company: '501' }, { contact: contactId(2), company: '501' }],
    notes: [newNote(1, contactId(1), 'Prefers to be called in the morning.', start)],
    conversations: [
      conversation(101, people[0]!, 'Squeaking brakes', 'My brakes squeak since the last service.', 3, 0, [
        newPart(1011, 'comment', '<p>Does it also happen when they are dry?</p>', fromAdmin('3'), minutes(12)),
        // Only teammates may see this one.
        newPart(1012, 'note', '<p>We used the old pads here. Offer a free exchange. @Ada Bello, is that right?</p>', fromAdmin('2'), minutes(15)),
        newPart(1013, 'comment', '<p>Yes, all the time.</p>', fromContact(people[0]!), minutes(40)),
      ]),
      conversation(102, people[3]!, 'Opening hours', 'Are you open on Sunday?', null, 60, []),
      conversation(103, people[1]!, 'Invoice', 'Can I get the invoice again?', 1, -300, [newPart(1031, 'comment', '<p>I have sent it to you.</p>', fromAdmin('1'), minutes(-280))], 'closed'),
    ],
    people: [
      { id: '1', name: 'Ada Bello', email: 'ada@example.com', administrator: true, role: null, active: true },
      { id: '2', name: 'Mei Tanaka', email: 'mei@example.com', administrator: false, role: '1', active: true },
      { id: '3', name: 'Jonas Weber', email: 'jonas@example.com', administrator: false, role: '2', active: true },
    ] as Omit<Schemas['Person'], 'roleName'>[],
    ticketLinks: [] as [string, string][],
    ticketCompanies: new Map<string, string | null>(),
    ticketChanges: new Map<string, Schemas['DeskTicket']['changes']>(),
    tickets: [] as (Schemas['ticket'] & { id: string })[],
    ticketTypes: [] as Schemas['DeskTicketType'][],
    ticketStates: (['submitted', 'in_progress', 'waiting_on_customer', 'resolved'] as const).map(
      (category, i): Schemas['DeskTicketState'] => ({ id: String(i + 1), category, name: null, customerName: null, archived: false }),
    ),
    roles: [
      { id: '1', name: 'Member', standard: true, conversations: 'all', permissions: ['write_conversations', 'see_contacts', 'write_contacts'] },
      { id: '2', name: 'Mechanic', standard: false, conversations: 'own', permissions: ['write_conversations'] },
    ] as Omit<Schemas['Role'], 'people'>[],
    teams: [
      { type: 'team', id: '11', name: 'Front desk', admin_ids: [1], distribution_method: 'manual' },
      { type: 'team', id: '12', name: 'Workshop', admin_ids: [2, 3], distribution_method: 'load_balanced', assignment_limit: 10 },
    ] as (Schemas['team'] & { id: string })[],
    views: [{ id: '21', name: 'Waiting for the workshop', state: 'open', assignee: 'any', team: '12', sort: 'waiting' }] as Omit<Schemas['InboxView'], 'open'>[],
    mentions: [{ conversation: '101', part: '1012', person: '1', name: 'Ada Bello', seen: false }] as Mention[],
    replies: [
      { id: '31', name: 'Opening hours', text: 'Hi {{user.first_name|fallback:"there"}},\n\nwe are open from Monday to Friday, 9 to 5.\n\n{{teammate.first_name}}', shared: true, updatedAt: start },
      { id: '32', name: 'Call back', text: 'Hi {{user.first_name}}, can we call you at {{user.phone}}?', shared: false, updatedAt: start },
    ] as Schemas['SavedReply'][],
    notices: [
      { id: '43', kind: 'flood', conversation: null, customer: null, by: null, count: 73, at: start + 1000, read: false, alert: true },
      { id: '42', kind: 'mention', conversation: '101', customer: 'Rosa Almeida', by: 'Mei Tanaka', count: 1, at: start + 900, read: false, alert: true },
      { id: '41', kind: 'assignment', conversation: '101', customer: 'Rosa Almeida', by: null, count: 1, at: start, read: true, alert: true },
    ] as Schemas['Notification'][],
    noticeSettings: { choices: { assignment: 'all', mention: 'all', message: 'all', unassigned: 'off', due: 'all', flood: 'all' }, emails: true, language: null, canEmail: true } as Schemas['NotificationSettings'],
    times: { '12': { zone: 'Europe/Berlin', hours: [1, 2, 3, 4, 5].map((day) => ({ day, from: 540, to: 1020 })), holidays: [{ date: '2026-12-25', name: 'Christmas', annual: true }], firstReply: 240, nextReply: 240, closing: null } } as Record<string, Schemas['ResponseTimes']>,
    retention: null as number | null,
    helpCenter: { id: '1', identifier: 'help', displayName: 'Help Center', websiteTurnedOn: true, url: 'http://localhost/help/', updatedAt: start } as Schemas['HelpCenterSettings'],
    helpCollections: [
      { id: '61', name: 'Getting started', description: 'First steps with your bike.', slug: 'getting-started', parentId: null, position: 0, publishedCount: 1, articleCount: 2, url: 'http://localhost/help/collections/getting-started', createdAt: start, updatedAt: start },
    ] as Schemas['HelpCollection'][],
    helpArticles: [
      { id: '71', title: 'Brake check', slug: 'brake-check', description: 'How to check your pads.', bodyHtml: '<p>Squeeze both levers before riding.</p>', state: 'published', collectionId: '61', collectionName: 'Getting started', authorId: '1', authorName: 'Ada Bello', position: 0, url: 'http://localhost/help/articles/brake-check', publishedAt: start, createdAt: start, updatedAt: start },
      { id: '72', title: 'Winter storage', slug: 'winter-storage', description: 'Draft seasonal notes.', bodyHtml: '<p>Keep tires inflated.</p>', state: 'draft', collectionId: '61', collectionName: 'Getting started', authorId: '1', authorName: 'Ada Bello', position: 1, url: null, publishedAt: null, createdAt: start, updatedAt: start },
    ] as Schemas['HelpArticle'][],
    widgetSecrets: [] as Schemas['WidgetSecret'][],
    widget: {
      enabled: true,
      accent_color: '#1a56db',
      background_color: '#ffffff',
      position: 'right',
      horizontal_padding: 20,
      vertical_padding: 20,
      title: 'Support',
      greeting: 'Hi! How can we help?',
      default_language: 'en',
      languages: ['en', 'de', 'fr', 'pt-BR', 'he'],
      allowed_origins: [],
      intercom_compat: false,
    } as Schemas['WidgetSettings'],
    log: [
      { id: '2', at: start + 600, person: { id: '1', name: 'Ada Bello' }, source: 'app', token: null, action: 'role_changed', subject: '2', label: 'Mechanic', count: null, changes: [{ field: 'conversations', before: 'all', after: 'own' }] },
      { id: '1', at: start, person: null, source: 'command', token: null, action: 'person_added', subject: '1', label: 'Ada Bello', count: null, changes: [{ field: 'administrator', before: 'false', after: 'true' }] },
    ] as Schemas['LogEntry'][],
    mailboxes: [
      { id: '61', name: 'Support', address: 'support@example.com', reply_domain: 'mail.example.com', enabled: true, is_default: true, handoff_delay_seconds: 120, check: null, created_at: start, updated_at: start },
    ] as Schemas['Mailbox'][],
    ignoredEmails: [
      { id: '71', mailbox_id: '61', message_id: 'ooo@example.com', from_address: 'rosa@example.com', to_address: 'support@example.com', subject: 'Out of office', reason: 'auto_submitted', detail: 'Auto-Submitted: auto-replied', created_at: start + 300 },
    ] as Schemas['IgnoredEmail'][],
    nextId: 1000,
  }
}
export type State = ReturnType<typeof seed>
