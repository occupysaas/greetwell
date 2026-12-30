# Greetwell

An open-source customer support product that you run yourself: a chat widget for websites, a
shared inbox, email, tickets and a help center. It is made to work with programs written for
Intercom. It is an independent clean-room project, not affiliated with Intercom, Inc.: see
[CLEAN_ROOM.md](CLEAN_ROOM.md).

**Status:** just started. You can sign in and see an empty app. The
[roadmap](docs/paths/README.md) says what comes next, and you can
[vote for what comes after 0.1.0](https://github.com/occupysaas/greetwell/issues?q=is%3Aissue%20state%3Aopen%20label%3Aroadmap-vote%20sort%3Areactions-%2B1-desc).

## Try it

With Docker or Podman and Compose:

```bash
docker compose up -d --build
docker compose run --rm greetwell add-user -email you@example.com -name "Your name" -admin
```

Then open <http://127.0.0.1:8080>. If that port is taken, put `GREETWELL_PORT=8090` in front of
the first command. `docker compose run --rm greetwell help` lists the settings, including single
sign-on and email.

When someone leaves the support team, lock them out:

```bash
docker compose run --rm greetwell deactivate-user -email them@example.com
```

## Take part

To help, read [CONTRIBUTING.md](CONTRIBUTING.md). To report a security problem,
follow the [security policy](SECURITY.md).

## License

[Apache License 2.0](LICENSE).
