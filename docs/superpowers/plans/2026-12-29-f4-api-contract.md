# F4: API contract and mock server, implementation plan

> **For agentic workers:** steps use checkboxes. Build one task after another.

**Goal:** `api/openapi.json` says what the server answers, and the Go types, TypeScript types and mock server follow from it.

**Architecture:** `extract.mjs` takes 88 operations from Intercom's MIT-licensed 2.14 description into `intercom.json`. `merge.mjs` joins it with our handwritten `own.json`. Generators write the types, and CI checks that they are current.

**Tech stack:** Node 26, openapi-typescript, openapi-fetch, ajv, oapi-codegen 2.9.0, Go 1.27.

**Spec:** [F4 design](../specs/2026-12-29-f4-api-contract-design.md)

## Global constraints

- Source: `intercom/Intercom-OpenAPI` at `5b910908fe227659f32c6c986b3944c04043e3a8`, `descriptions/2.14`, checked by SHA-256.
- No descriptions or examples of Intercom's in the contract. Its MIT notice goes in `NOTICE`.
- The compatible API is at the root. Our own operations are under `/api/greetwell/1`.
- Every answer of the compatible API has `X-Greetwell-API-Version: 2.14`. An unknown `Intercom-Version` gets 400.
- Made-up people only, at `example.com`.

## Review focus

- A path that looks like ours, such as `/api/greetwellx`, gets Intercom's error form.
- The web app's pages under `/app/` never get the version header or a 400 for it.
- A refused request from another site gets the form of the API that it asked.
- A server error in Intercom's form doesn't say what went wrong inside.
- The mock's list of conversations doesn't include the text of a private note.

## Task 1: Contract

**Files:** `api/{extract.mjs,merge.mjs,operations.json,own.json,intercom.json,openapi.json,oapi-codegen.yaml,package.json}`, `internal/api/{doc.go,types.gen.go}`, `web/src/api/schema.d.ts`, `NOTICE`

**Produces:** operations with `x-source`, and `x-planned` until built. Go package `api`. TypeScript `paths`, `operations`, `components`.

- [ ] `operations.json` lists the 88 operations by item, and `extract` fails for a missing or repeated one.
- [ ] `nullable` becomes a type that includes null.
- [ ] `npm run generate` in `api/` twice gives the same files. `go vet ./internal/api` passes.

## Task 2: Server

**Files:** `internal/httpapi/{httpapi.go,compatible.go,compatible_test.go}`, `internal/server/{server.go,server_test.go}`

**Produces:** `httpapi.IsCompatible(path string) bool`, `httpapi.Compatible(next http.Handler) http.Handler`. `WriteError` picks the form by path.

- [ ] Tests first: the review focus above, the version header, and `TestContract` with `x-planned` and `x-source`.
- [ ] One entry in `errors` for each field, with `field` set.

## Task 3: Web client and mock server

**Files:** `web/src/api/client.ts`, `web/src/stores/session.ts`, `web/src/pages/SignInPage.vue`, `web/mock/*`, `web/vite.config.ts`, `web/package.json`

- [ ] Every operation is called in the mock and its answer checked against the contract.
- [ ] Written contacts and conversations are kept, wrong requests get 400 in the right form, and signed-out ones 401.
- [ ] `npm run dev:mock` shows the app without the Go server.

## Task 4: CI and documents

**Files:** `.github/workflows/ci.yml`, `.github/dependabot.yml`, `Dockerfile`, `.dockerignore`, `scripts/test-local.sh`, `CLEAN_ROOM.md` (the approved wording), `CONTRIBUTING.md`, `docs/compat/decisions.md`, `docs/paths/*`

- [ ] CI generates the Go and TypeScript files again, and fails if they differ.
- [ ] C2 needs V1 and V6 needs C2, in `items.json`, the roadmap and both issues.
