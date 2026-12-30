# F1: Source policy and project rules

Status: approved by the maintainer (2026-12-29). Issue: [#1](https://github.com/occupysaas/greetwell/issues/1).

## Intent

Anyone, or any agent, who picks up an item can tell which sources they may use, how to claim
work and how it gets merged. The rules are in place before any code is.

## Decided by the maintainer

- **No trial account for now.** Greetwell relies on public sources. An account can be
  considered later, for behavior that they leave unclear.

## Approaches

1. **Adapt SereneHR's files (chosen).** They came from Gidora through Sophidora, and already
   fit specs, plans, `docs/agents.md` and a product full of personal data.
2. **Adapt Gidora's files,** as the brief says. They describe Gidora's own code and an
   older design process, so more would have to be rewritten.
3. **Write new ones.** The rules would drift from the sibling projects for no gain.

## Files

Adapted from SereneHR at `cc6d7acf6c6c6a0919c59d9e4bb592a6f617b55d`:

| File | What changes for Greetwell |
|---|---|
| `AGENTS.md`, and `CLAUDE.md` that points to it | Intercom's sources. No Intercom account at all for now. A private note never reaches a customer. Visitors are untrusted. |
| `CONTRIBUTING.md` | The same, plus the voting link. Leaves out the API contract and test commands, which F3 and F4 add when they exist. |
| `NOTICE` | Independence and trademark statement. F3 and F4 add their sources when they copy something. |
| `SECURITY.md` | Scope: widget, visitor identity, private notes, email, imports, webhooks. |
| `.github/pull_request_template.md` | Intercom instead of BambooHR, and a check for private notes. |
| `.github/ISSUE_TEMPLATE/feature-request.yml` | Asks about support teams. Points to the voting issues first. |

Also new: `LICENSE` (Apache-2.0, unchanged text). The brief doesn't list it, but the
repository is public and has no licence, so nobody may legally reuse or contribute to it yet.

`docs/agents.md` already allows Grok beside Codex. The roadmap labels already exist.
The request form needs one more, `feature-request`.

## Proposed changes to CLEAN_ROOM.md

These need the maintainer's permission. Everything else in the file stays as it is.

1. Remove the line "DRAFT for the maintainer to edit and approve in item F1."
2. Replace the client libraries entry, because not all of them have a licence:

   > - **Intercom's open-source client libraries that have a licence:** Node and Go (Apache-2.0),
   >   Ruby, PHP and Java (MIT). Run them to test. Record the version. The Python library
   >   has no licence, so don't use it until Intercom adds one.

3. Add under "Behavior observation":

   > - **Not in use yet:** for now, nobody observes an Intercom account for Greetwell. The
   >   maintainer will say here when that changes.

4. Make the Chatwoot sentence clear. It forbids reading `enterprise/`, which could suggest
   that the rest may be read, though the permitted sources don't list it:

   > Chatwoot may be used as a program to learn what people expect. Don't read or copy its code.

### Licences checked on 2026-12-29

| Repository | Licence | Where it says so |
|---|---|---|
| Intercom-OpenAPI at `5b910908` | MIT | `LICENSE.md` |
| intercom-node | Apache-2.0 | `LICENSE`, `package.json` |
| intercom-go (last pushed in 2024) | Apache-2.0 | `LICENSE` |
| intercom-ruby | MIT | `MIT-LICENSE` |
| intercom-php | MIT | only `composer.json` |
| intercom-java | MIT | only `build.gradle` |
| python-intercom | none found | no licence file, nothing in its README, `pyproject.toml` or on PyPI |

## Repository setting

Turn on GitHub's private vulnerability reporting, which is off. `SECURITY.md` links to it.

## Out of scope

Any code, CI and the README for users. F3 brings the first two.

## Done when

- Every file above is on `main`, and every link in them works.
- No text about BambooHR, HR or SereneHR's code is left over, except where a source is named.
- The maintainer has approved `CLEAN_ROOM.md`.
