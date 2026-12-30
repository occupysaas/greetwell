// @vitest-environment node
import { beforeEach, describe, expect, it } from 'vitest'
import { operationList, type OperationId } from './contract.ts'
import { ada, contactId } from './data.ts'
import { sample, type Schema } from './sample.ts'
import { ajv, createMockServer, described, pointer } from './server.ts'

let handle: ReturnType<typeof createMockServer>
beforeEach(() => {
  handle = createMockServer()
})
async function call(method: string, path: string, body?: unknown) {
  const response = await handle(new Request(`http://localhost${path}`, { method, ...(body !== undefined && { body: JSON.stringify(body) }) }))
  const text = await response.text()
  const type = response.headers.get('Content-Type')
  return { status: response.status, type, body: text && type === 'application/json' ? JSON.parse(text) : text }
}

const own = '/api/greetwell/1'
/** Requests that the contract alone can't make up. */
const examples: Partial<Record<OperationId, { path?: Record<string, string>; body?: unknown; before?: [string, string, unknown] }>> = {
  signIn: { body: { email: ada.email, password: 'correct horse' } },
  listTokens: { before: ['POST', `${own}/tokens`, { name: 'Script' }] },
  deleteToken: { path: { id: '1000' }, before: ['POST', `${own}/tokens`, { name: 'Script' }] },
  retrieveAdmin: { path: { admin_id: '2' } },
  ShowContact: { path: { contact_id: contactId(1) } },
  ShowContactByExternalId: { path: { external_id: 'customer-1' } },
  CreateContact: { body: { email: 'ines@example.com', avatar: 'https://example.com/ines.png' } },
  UpdateContact: { path: { contact_id: contactId(1) }, body: { avatar: 'https://example.com/rosa.png' } },
  DeleteContact: { path: { contact_id: contactId(1) } },
  RetrieveACompanyById: { path: { company_id: '501' } },
  retrieveConversation: { path: { conversation_id: '101' } },
  replyConversation: { path: { conversation_id: '101' }, body: { message_type: 'comment', type: 'admin', admin_id: '1', body: '<p>Hello</p>' } },
}
const redirects = new Set<OperationId>(['startSingleSignOn', 'finishSingleSignOn', 'signedOut'])

describe('every operation answers as the contract says', () => {
  it.each(operationList.filter((o) => !redirects.has(o.id)))('$id', async (operation) => {
    const { id, method, path, parameters, status } = operation
    const example = examples[id]
    if (example?.before) await call(...example.before)
    const value = (p: (typeof parameters)[number]) => String(sample(p.schema as Schema))
    const address = path.replace(/\{(\w+)\}/g, (_, name) => example?.path?.[name] ?? value(parameters.find((p) => p.name === name)!))
    const query = new URLSearchParams(parameters.filter((p) => p.in === 'query' && p.required).map((p) => [p.name, value(p)]))
    const wanted = described(operation).requestBody?.content?.['application/json']?.schema
    const reply = await call(method, `${address}?${query}`, example?.body ?? (wanted && sample(wanted)))
    expect([reply.status, reply.body]).toEqual([status, expect.anything()])
    if (reply.type !== 'application/json') return
    if (!described(operation).responses[status]?.content?.['application/json']?.schema) return
    const validate = ajv.compile({ $ref: pointer('paths', path, method.toLowerCase(), 'responses', String(status), 'content', 'application/json', 'schema') })
    validate(reply.body)
    expect(validate.errors ?? []).toEqual([])
  })
})

it('lists page by page', async () => {
  const first = (await call('GET', '/conversations?per_page=2')).body
  expect(first).toMatchObject({ type: 'conversation.list', total_count: 3, pages: { page: 1, total_pages: 2 } })
  const second = (await call('GET', `/conversations?per_page=2&starting_after=${first.pages.next.starting_after}`)).body
  expect(second.conversations).toHaveLength(1)
  expect(second.pages).toMatchObject({ page: 2 })
  expect(second.pages.next).toBeUndefined()
})

it('leaves private notes out of the list', async () => {
  expect(JSON.stringify((await call('GET', '/conversations/101')).body)).toContain('free exchange')
  expect(JSON.stringify((await call('GET', '/conversations')).body)).not.toContain('free exchange')
})

it('keeps what was written', async () => {
  const { body } = await call('POST', '/contacts', { role: 'lead', email: 'ines@example.com' })
  await call('PUT', `/contacts/${body.id}`, { name: 'Ines Costa' })
  expect((await call('GET', `/contacts/${body.id}`)).body).toMatchObject({ role: 'lead', email: 'ines@example.com', name: 'Ines Costa' })
  await call('DELETE', `/contacts/${body.id}`)
  expect((await call('GET', `/contacts/${body.id}`)).status).toBe(404)

  const reply = { message_type: 'comment', type: 'user', intercom_user_id: contactId(4), body: 'Or on Saturday?' }
  expect((await call('POST', '/conversations/102/reply', reply)).status).toBe(200)
  const { conversation_parts: parts } = (await call('GET', '/conversations/102')).body.conversation_parts
  expect(parts).toMatchObject([{ body: 'Or on Saturday?', author: { type: 'lead', email: 'visitor@example.com' } }])
})

it('refuses what the contract does not allow, in the form of the API that was asked', async () => {
  for (const [method, path, body, status] of [
    ['GET', '/contacts/none', undefined, 404],
    ['GET', '/nothing', undefined, 404],
    ['PATCH', '/contacts', undefined, 405],
    ['POST', '/contacts', { name: 'Ines' }, 400],
    ['POST', '/conversations/101/reply', { type: 'admin' }, 400],
    ['GET', '/conversations?per_page=many', undefined, 400],
    ['POST', `${own}/session`, { email: 'ada@example.com' }, 400],
    ['GET', `${own}/nothing`, undefined, 404],
  ] as const) {
    const reply = await call(method, path, body)
    expect([method, path, reply.status]).toEqual([method, path, status])
    if (path.startsWith(own)) expect(reply.body.error.message).toBeTruthy()
    else {
      expect(reply.body.type).toBe('error.list')
      expect(reply.body.errors[0]).toMatchObject({ code: status === 400 ? 'parameter_invalid' : status === 404 ? 'not_found' : 'bad_request', message: expect.any(String) })
    }
  }
})

it('needs someone who is signed in', async () => {
  await call('DELETE', `${own}/session`)
  const reply = await call('GET', '/contacts')
  expect([reply.status, reply.body.errors[0].code]).toEqual([401, 'unauthorized'])
  expect((await call('GET', `${own}/session`)).body).toEqual({ user: null })
})
