# Contributing to Greetwell

Thanks for your interest in Greetwell. This guide covers how to propose changes
and what every contribution must agree to.

## Before you start

1. **Read [CLEAN_ROOM.md](CLEAN_ROOM.md).** It says which sources you may use
   and who may observe Intercom. Every contribution must follow it.
2. **Claim the work.** Pick a free item from the
   [roadmap](docs/paths/README.md#free-items) and comment `claiming` on its
   issue. Wait for the maintainer to add `claimed`. For a bug, comment on its
   issue.
3. **Agree on anything else first.** Open an issue before starting something
   substantial that isn't on the roadmap.

Items after 0.1.0 can be [voted for](docs/paths/README.md#voting). For something
that isn't on the roadmap, open a
[feature request](https://github.com/occupysaas/greetwell/issues/new?template=feature-request.yml).

Report security problems in private, as [SECURITY.md](SECURITY.md) describes.

## Clean-room rules in short

[CLEAN_ROOM.md](CLEAN_ROOM.md) is the policy. These are the parts that are
easiest to get wrong:

- **Use only the permitted sources.** Ask the maintainer before using another.
- **Take the API description from Intercom's MIT-licensed repository,** record the
  commit and keep the notice. Its documentation site may be read, but nothing
  from it may be copied.
- **Read and run only the client libraries that the policy names,** and copy
  nothing from them. Intercom's Python
  library has no licence, so don't use it.
- **Don't read the code of Chatwoot or Zammad.** Chatwoot may be used as a program.
- **Don't test against Intercom.** Nobody observes an Intercom account for
  Greetwell for now.
- **Never inspect or copy** Intercom's software, interface code, styles, icons,
  images, documentation or product text.
- **Never contribute confidential knowledge,** for example from an NDA or from
  employment at Intercom.
- **Name the public source** of every API operation. When the sources leave a
  behavior open, choose one and record it in `docs/compat/decisions.md`.
- **Record the commit** when you take code from Gidora or another OccupySaaS
  project.
- **Give your agents the same rules.** You are responsible for what they read
  and write.

By opening a pull request, you confirm that your contribution was produced
under this policy.

## Rules

- **One roadmap item or one bug per pull request.** If an item seems to need
  more, raise it on its issue rather than widening it.
- **Tests are required.** New behavior comes with a test that fails without it.
  Anything with access checks is also tested with someone who isn't allowed.
- **The full test suite runs in GitHub Actions** for each pull request. Keep each
  test job under 15 minutes.
- **No required test measures time.** Performance tests are optional and
  started by hand.
- **One access rule.** Lists, search, reports, email, webhooks and exports all ask
  the same code what a person may see. Nothing decides it by itself.
- **A private note never reaches a customer.** Test it wherever a conversation is
  sent or shown.
- **Visitors are untrusted.** Check and limit everything that comes from the
  widget or by email.
- **Interface text is translatable,** and every page works with a keyboard.
- **Interface work follows the
  [UI/UX guidelines](docs/agents.md#uiux-guidelines).**
- **Never edit a migration that has merged.** A new one takes its number when
  its branch merges: the next one after the latest on `main`.
- **Dependencies** follow the licence rules in
  [CLEAN_ROOM.md](CLEAN_ROOM.md#dependencies).
- **No secrets or real data** in code, issues or logs. That includes a
  customer's exported conversations. Write every issue as if it were public.

## Working on an item

1. Read its brief in [docs/paths](docs/paths/README.md).
2. **Spec:** settle the brief's open decisions in `docs/superpowers/specs/`, and
   get the maintainer's approval.
3. **Plan:** write the steps in `docs/superpowers/plans/`, and get the
   maintainer's approval before building.
4. **Build** on a branch in your fork, named after the brief, for example
   `v1-conversations`.
5. **Open a pull request** against `main` that says `Closes #<issue>`. Say how
   the change follows [CLEAN_ROOM.md](CLEAN_ROOM.md), and name the public source
   of any compatible behavior.

The maintainer merges when CI is green. If you stop before then, comment
`released` on the issue and say where the work stands.

Most of Greetwell is built with AI coding agents.
[Working with agents](docs/agents.md) suggests who does what and has prompts for
building and reviewing. Whichever tools you use, the model that built a change
shouldn't be the one that reviews it.

## Where things are

| Address | What |
|---|---|
| `/app/` | The web app, in `web/`. `/` leads there |
| `/api/greetwell/1/` | Greetwell's own API, described in `api/openapi.json` |
| `/widget/`, `/help/` | Kept free for the widget and the help center |
| Everything else | The compatible API, such as `/contacts`. 404 in JSON until an operation is built |

A fix to code that came from a sibling project may be needed there too: [NOTICE](NOTICE) lists
them. Say so in the pull request.

## The API contract

`api/openapi.json` says what the server answers. It is made from `api/own.json`, which is written by
hand, and from the operations of Intercom's that `api/operations.json` lists. Don't edit it, or the Go
and TypeScript types, by hand.

- **Building an operation of Intercom's:** move it from `planned` to `built` in `operations.json`, and
  add its route.
- **Adding one of our own:** describe it in `own.json`.
- **Then,** in `api/`: `npm ci` once, and `npm run generate`. After adding an operation of Intercom's
  that wasn't listed, run `npm run extract` first.

`npm run dev:mock` in `web/` runs the web app without a server, with the made-up data in `web/mock/`.

## Running a part of the tests

`scripts/test-local.sh go`, `web` or `browser` runs the same checks as CI for that part. For one
package, start its database with `scripts/test-local.sh go` once, and then:

```bash
GREETWELL_TEST_DATABASE_URL=postgres://postgres:local@127.0.0.1:55891/postgres go test ./internal/auth
```

`scripts/smoke-compose.sh` builds the image and tries it. You need Docker or Podman, Go, Node 26 and,
once, `npx playwright install chromium` in `web/`.

## Licence and sign-off

Greetwell is licensed under the [Apache License 2.0](LICENSE), and contributions are accepted under the same terms.

Sign off every commit to certify the
[Developer Certificate of Origin 1.1](https://developercertificate.org/): that
you wrote the change, or otherwise have the right to submit it.

```bash
git commit -s -m "your message"
```

Use your real name and an email address you control. To sign off commits you've
already made, run `git rebase --signoff main`.
