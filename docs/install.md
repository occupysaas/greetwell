# Install

You need a computer with Linux, or macOS to try it out, and [Docker](https://docs.docker.com/engine/install/) with Compose.
Podman with Compose works too. Greetwell runs on amd64 and arm64.

**Not production ready.** The only release so far is a preview,
[0.1.0-rc.1](https://github.com/occupysaas/greetwell/releases/tag/v0.1.0-rc.1), for trying Greetwell out. Don't use it for real
customers yet.

## With Docker

Each [release](https://github.com/occupysaas/greetwell/releases) has the commands for its version. They download
`compose.yaml`, `backup.sh` and `restore.sh`, check them, start Greetwell with its database, and add the first account.
Then it answers at <http://127.0.0.1:8080>, only on that computer.

If the port is taken, write `GREETWELL_PORT=8090` into the file `.env` beside `compose.yaml` before you start it.

## So that others can reach it

Put a web server that does HTTPS in front of it, such as [Caddy](https://caddyserver.com), on the same computer. This is all
that Caddy needs in its `Caddyfile`:

```text
support.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Then tell Greetwell in `.env`, and start it again with `docker compose up -d --no-build`:

```bash
GREETWELL_URL=https://support.example.com
GREETWELL_PROXIES=172.18.0.0/16
```

`GREETWELL_PROXIES` is the network that the requests come from. With Docker it is the one that this prints:

```bash
docker network inspect greetwell_default -f '{{(index .IPAM.Config 0).Subnet}}'
```

Without it, a few wrong passwords from one person can stop everyone from signing in for a while.

If a proxy hides visitors' networks because it isn't in `GREETWELL_PROXIES`, the widget can't
limit new visitors, enforce any other network limits or offer network blocking. Someone can
start again as a new visitor. Limits per visitor still work. Check **Team → Widget** for a warning.

Another web server must also pass on answers at once, without collecting them first, or live updates come late.

## Email and single sign-on

`docker compose run --rm greetwell help` explains each setting. They go into `.env` too. This sends a message to try them:

```bash
docker compose run --rm greetwell test-email -to you@example.com
```

`.env` has secrets then. `chmod 600 .env` keeps others on the computer from reading it.

To receive customer emails and answer them in the inbox, see [Answer by email](email.md).

## Before you enter real customers

- Set up [backups](backup.md), and restore one to see that it works.
- Read what to do about [customers' data](privacy.md).

## Without Docker

Each release also has a single program for Linux and macOS. It needs PostgreSQL 18 or later:

```bash
export GREETWELL_DATABASE_URL='postgres://greetwell@db.example.com/greetwell?sslmode=verify-full'
greetwell add-user -email you@example.com -name "Your name" -admin
greetwell
```

Put the database's password into `~/.pgpass`: others on the computer can see what is in a command. macOS warns about the
program, because Apple hasn't signed it.
