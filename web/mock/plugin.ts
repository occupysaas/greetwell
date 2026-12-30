import type { IncomingMessage, ServerResponse } from 'node:http'
import type { Plugin } from 'vite'
import { createMockServer } from './server.ts'

/** Answers API requests from the mock server, in `npm run dev:mock`. */
export function mockApi(): Plugin {
  const handle = createMockServer()
  const streams = new Set<ServerResponse>()
  async function middleware(req: IncomingMessage, res: ServerResponse, next: (error?: unknown) => void) {
    // The web app has /app. The compatible API has the root.
    if (/^\/(app(\/|\?|$)|\?|$)/.test(req.url ?? '')) return next()
    try {
      const chunks: Buffer[] = []
      for await (const chunk of req) chunks.push(chunk as Buffer)
      const hasBody = chunks.length > 0
      const reply = await handle(new Request(`http://${req.headers.host}${req.url}`, {
        method: req.method, ...(hasBody && { body: Buffer.concat(chunks), headers: { 'Content-Type': req.headers['content-type'] ?? '' } }),
      }))
      res.writeHead(reply.status, Object.fromEntries(reply.headers))
      const text = Buffer.from(await reply.arrayBuffer())
      if (reply.headers.get('Content-Type') === 'text/event-stream') {
        res.write(text)
        streams.add(res)
        res.on('close', () => streams.delete(res))
        return
      }
      res.end(text)
      // The real server says what changed. Here every page loads again.
      if (req.method !== 'GET' && reply.ok && !req.url?.includes('/presence/')) for (const stream of streams) stream.write('data: {"kind":"resync"}\n\n')
    } catch (error) {
      next(error)
    }
  }
  return { name: 'greetwell-mock-api', configureServer: (server) => void server.middlewares.use(middleware) }
}
