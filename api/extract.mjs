// Writes intercom.json: the operations that operations.json lists, taken from Intercom's
// MIT-licensed API description (see NOTICE). Only needed after adding an operation or moving
// to a newer commit. It downloads the file at the recorded commit.
// Descriptions and examples are left out: the contract only needs the shapes.
import { createHash } from 'node:crypto'
import { readFileSync, writeFileSync } from 'node:fs'
import { STATUS_CODES } from 'node:http'
import { parse } from 'yaml'

const here = (name) => new URL(name, import.meta.url)
const { commit, version, sha256, planned, built } = JSON.parse(readFileSync(here('operations.json'), 'utf8'))
const file = `descriptions/${version}/api.intercom.io.yaml`
const address = `https://raw.githubusercontent.com/intercom/Intercom-OpenAPI/${commit}/${file}`
const reply = await fetch(address)
if (!reply.ok) throw new Error(`${address}: ${reply.status}`)
const text = await reply.text()
const sum = createHash('sha256').update(text).digest('hex')
if (sum !== sha256) throw new Error(`the file has changed: its SHA-256 is ${sum}`)
const doc = parse(text, { maxAliasCount: -1 })

// Keys of these objects are names, so a property called "title" stays.
const nameMaps = new Set(['properties', 'content', 'headers'])
const prose = new Set(['description', 'summary', 'example', 'examples', 'title', 'externalDocs', 'xml', 'tags', 'security', 'deprecated'])
// The description is OpenAPI 3.0, where `nullable` stands beside the type. In 3.1, null is a type.
function orNull({ nullable, ...schema }) {
  if (!nullable) return schema
  if (typeof schema.type !== 'string') return Object.keys(schema).length ? { anyOf: [schema, { type: 'null' }] } : schema
  return { ...schema, type: [schema.type, 'null'], ...(schema.enum && { enum: [...schema.enum, null] }) }
}
function strip(node, names = false) {
  if (Array.isArray(node)) return node.map((n) => strip(n))
  if (node === null || typeof node !== 'object') return node
  const out = {}
  for (const [key, value] of Object.entries(node)) {
    if (!names && (prose.has(key) || key.startsWith('x-'))) continue
    // The choices overlap in places, and then a valid request matches more than one.
    out[!names && key === 'oneOf' ? 'anyOf' : key] = strip(value, !names && nameMaps.has(key))
  }
  if (names) return out
  // Contact ids are called UUIDs but have 24 characters, and addresses are often relative. In
  // Go, a customer's mistyped address would make the whole answer fail.
  if (['uuid', 'email', 'uri'].includes(out.format)) delete out.format
  // Times are numbers here, and these formats are only defined for text.
  if (out.type === 'integer' && !['int32', 'int64'].includes(out.format)) delete out.format
  // An object that says nothing more can have anything in it.
  if (out.type === 'object' && !['properties', 'additionalProperties', 'allOf', 'anyOf'].some((key) => key in out)) out.additionalProperties = true
  // Choices such as "email or role is required" have no fields of their own. Beside the
  // fields, they would make the TypeScript type `unknown`.
  if (out.properties && out.anyOf?.every((choice) => Object.keys(choice).join() === 'required')) {
    out.allOf = [...(out.allOf ?? []), { anyOf: out.anyOf }]
    delete out.anyOf
  }
  return orNull(out)
}
const resolve = (ref) => ref.slice(2).split('/').reduce((node, key) => node[key], doc)
const inline = (node) => (node?.$ref ? resolve(node.$ref) : node)
// We only read and write JSON. Other types stay where an operation has no JSON: files.
function onlyJSON(content) {
  if (!content) return undefined
  const json = content['application/json']
  if (json) return { 'application/json': strip(json) }
  const files = Object.entries(content).filter(([type]) => !type.endsWith('/xml'))
  return files.length ? Object.fromEntries(files.map(([type, value]) => [type, strip(value)])) : undefined
}

const byId = new Map()
for (const [path, methods] of Object.entries(doc.paths)) {
  for (const [method, op] of Object.entries(methods)) if (op.operationId) byId.set(op.operationId, { path, method, op, shared: methods.parameters })
}
const paths = {}
const wanted = [planned, built].flatMap((part) => Object.values(part).flat())
if (new Set(wanted).size !== wanted.length) throw new Error('an operation is listed twice')
for (const id of wanted.sort()) {
  const found = byId.get(id)
  if (!found) throw new Error(`no operation ${id}`)
  const { op } = found
  const parameters = [...(found.shared ?? []), ...(op.parameters ?? [])].map(inline).filter((p) => p.in !== 'header').map((p) => strip(p))
  const body = inline(op.requestBody)
  const responses = {}
  for (const [status, value] of Object.entries(op.responses)) {
    const content = status.startsWith('2') ? onlyJSON(inline(value).content) : { 'application/json': { schema: { $ref: '#/components/schemas/error' } } }
    responses[status] = { description: STATUS_CODES[status], ...(content && { content }) }
  }
  ;(paths[found.path] ??= {})[found.method] = {
    operationId: id,
    summary: op.summary,
    'x-source': `intercom/Intercom-OpenAPI ${commit.slice(0, 7)} ${file}`,
    ...(parameters.length && { parameters }),
    ...(body && { requestBody: { required: !!body.required, content: onlyJSON(body.content) } }),
    responses,
  }
}
// What the description only has in its text or in the client libraries, or has wrong.
const parameter = (name, type) => ({ name, in: 'query', schema: { type } })
for (const [path, method] of [['/contacts', 'get'], ['/contacts/{contact_id}/companies', 'get'], ['/contacts/{contact_id}/notes', 'get'], ['/companies/{company_id}/contacts', 'get'], ['/companies', 'get'], ['/companies/list', 'post']]) {
  const operation = paths[path][method]
  const missing = [parameter('page', 'integer'), parameter('per_page', 'integer'), parameter('starting_after', 'string')]
  operation.parameters = [...(operation.parameters ?? []), ...missing.filter((p) => !operation.parameters?.some((q) => q.name === p.name))]
}
const newNote = paths['/contacts/{contact_id}/notes'].post
newNote.parameters.find((p) => p.name === 'contact_id').schema = { type: 'string' } // it says integer
newNote.requestBody.content['application/json'].schema.properties.admin_id = { type: ['string', 'integer'] } // its example has a number
paths['/conversations'].get.parameters.push(parameter('page', 'integer'))
for (const path of ['/conversations/{conversation_id}/reply', '/conversations/{conversation_id}/parts']) paths[path].post.parameters.push({ name: 'display_as', in: 'query', schema: { type: 'string' } })
// Only the schemas that these operations reach.
const schemas = {}
function keep(node) {
  if (Array.isArray(node)) node.forEach(keep)
  else if (node && typeof node === 'object') {
    for (const [key, value] of Object.entries(node)) {
      if (key !== '$ref' || typeof value !== 'string') keep(value)
      else {
        const name = value.split('/').at(-1)
        if (!schemas[name]) keep((schemas[name] = strip(resolve(value))))
      }
    }
  }
}
keep(paths)
// The update description explicitly lets null remove the company.
schemas.update_ticket_request.properties.company_id.type = ['string', 'null']
// In the examples teammates are numbers, and a contact answers with quick_reply and no body.
for (const name of ['admin_reply', 'close', 'snooze', 'open', 'assign', 'detach_contact_from', 'attach_contact_to']) {
  const { properties } = schemas[`${name}_conversation_request`]
  for (const id of ['admin_id', 'assignee_id']) if (properties[id]) properties[id] = { type: ['string', 'integer'] }
}
const answer = schemas.contact_reply_base_request
answer.properties.message_type.enum = ['comment', 'quick_reply']
answer.required = answer.required.filter((name) => name !== 'body')
// In Go these would have the names of our Error and of ticket_type.
schemas.error['x-go-name'] = 'ErrorList'
schemas.ticket.properties.type['x-go-type-name'] = 'TicketObject'
const sorted = (o) => Object.fromEntries(Object.entries(o).sort(([a], [b]) => (a < b ? -1 : 1)))
writeFileSync(here('intercom.json'), JSON.stringify({ paths: sorted(paths), schemas: sorted(schemas) }, null, 1) + '\n')
console.log(`${wanted.length} operations, ${Object.keys(schemas).length} schemas`)
