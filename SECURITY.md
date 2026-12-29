# Security policy

## Supported versions

Security fixes go into the latest release.

| Version | Supported |
|---|---|
| 2.0.x | Yes |
| 1.1.x and earlier | No. 2.0 needs a new, empty database |

## Report a vulnerability

Please don't open a public issue for a security problem. Report it privately instead:

- [Report a vulnerability on GitHub](https://github.com/daffaalfandy/simpul-helpdesk/security/advisories/new) (preferred), or
- email m.daffaalfandy@gmail.com.

Include what an attacker can do, the steps or a proof of concept, the version or commit, and your setup (reverse proxy, tunnel, mail server) when it matters. You'll get an answer in the advisory or by email. Once a fix is released, the advisory is published and credits you, unless you'd rather not be named.

## Running SimDesk safely

- Run with `APP_ENV=prod` behind HTTPS (a reverse proxy or a tunnel), and set `TRUSTED_PROXIES` to that proxy's address only, so the sign-in limits see real client addresses.
- Generate your own `ENCRYPTION_KEY` and keep it secret. SimDesk refuses the public development key in production.
- Use two database roles: the owner in `MIGRATE_DATABASE_URL`, set only while you run `simdesk migrate`, and a restricted one in `DATABASE_URL` for the app. Then even someone who takes over the app can't rewrite the audit log. The README shows how.
- Never load the demo data (`simdesk seed`) on an install other people can reach: every demo account shares a password printed in this repository.
- Keep a mail catcher such as Mailpit private or behind a password: it holds password reset and invite links.
