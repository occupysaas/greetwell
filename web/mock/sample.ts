// Makes an answer from a schema, for operations that have no handler of their own.
import contract from '../../api/openapi.json' with { type: 'json' }

export interface Schema {
  $ref?: string
  type?: string | string[]
  const?: unknown
  enum?: unknown[]
  format?: string
  pattern?: string
  minimum?: number
  minLength?: number
  properties?: Record<string, Schema>
  items?: Schema
  allOf?: Schema[]
  oneOf?: Schema[]
  anyOf?: Schema[]
}
const named = contract.components.schemas as unknown as Record<string, Schema>
const formats: Record<string, string> = {
  date: '2026-12-29', 'date-time': '2026-12-29T09:00:00Z', email: 'mei@example.com', uuid: '0197f0a0-0000-7000-8000-000000000002', uri: 'https://example.com/', time: '09:00:00Z', byte: 'bWFkZSB1cA==',
}

/** `within` holds the schemas around this one, so one that contains itself ends. */
export function sample(schema: Schema, within: string[] = []): unknown {
  if (schema.$ref) {
    const name = schema.$ref.split('/').at(-1)!
    return within.includes(name) ? null : sample(named[name]!, [...within, name])
  }
  if (schema.const !== undefined) return schema.const
  if (schema.enum) return schema.enum[0]
  const parts = [...(schema.allOf ?? []), ...(schema.oneOf ?? schema.anyOf ?? []).slice(0, 1)]
  if (parts.length > 0) {
    const values = parts.map((s) => sample(s, within))
    // A choice of plain values, such as a text or a number.
    if (!schema.properties && values.length === 1) return values[0]
    return Object.assign({}, schema.properties && sample({ type: 'object', properties: schema.properties }, within), ...values)
  }
  const type = Array.isArray(schema.type) ? schema.type[0] : (schema.type ?? (schema.properties ? 'object' : undefined))
  switch (type) {
    case 'object':
      return Object.fromEntries(Object.entries(schema.properties ?? {}).flatMap(([name, s]) => {
        const recursive = s.$ref && within.includes(s.$ref.split('/').at(-1)!)
        return recursive ? [] : [[name, sample(s, within)]]
      }))
    case 'array':
      return schema.items?.$ref && within.includes(schema.items.$ref.split('/').at(-1)!) ? [] : [sample(schema.items ?? {}, within)]
    case 'integer':
    case 'number':
      return Math.max(schema.minimum ?? 1, 1)
    case 'boolean':
      return true
    case 'string':
      return formats[schema.format ?? ''] ?? '1'.padEnd(schema.minLength ?? 1, '0')
    default:
      return null
  }
}
