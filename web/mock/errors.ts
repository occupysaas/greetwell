/** Thrown by a handler to answer with an error in the API's error format. */
export class ApiError extends Error {
  readonly status: number
  readonly fields?: Record<string, string>
  constructor(status: number, message: string, fields?: Record<string, string>) {
    super(message)
    this.status = status
    this.fields = fields
  }
}
export const notFound = () => new ApiError(404, 'There is nothing at this address.')

/** The same as httpapi.IsCompatible in Go, for the addresses that the mock server gets. */
export const isCompatible = (path: string) => !/^\/(api\/greetwell|healthz)(\/|$)/.test(path)
const codes: Record<number, string> = { 401: 'unauthorized', 403: 'action_forbidden', 404: 'not_found', 409: 'conflict' }

/** An error in the form of the API that was asked. */
export function errorBody(path: string, status: number, message: string, fields?: Record<string, string>) {
  if (!isCompatible(path)) return { error: { message, ...(fields && { fields }) } }
  const errors = fields
    ? Object.entries(fields).map(([field, text]) => ({ code: 'parameter_invalid', message: text, field }))
    : [{ code: codes[status] ?? 'bad_request', message }]
  return { type: 'error.list', request_id: crypto.randomUUID(), errors }
}
