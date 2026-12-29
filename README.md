# SimDesk

**SimDesk** (Simpul Helpdesk) is an open-source, self-hosted helpdesk for IT vendors who support client organisations. One install holds one or more vendor organizations, each with its own clients, projects, tickets and settings.

## Features

**For your clients**
- A portal to report incidents and request services from your catalogue, follow every ticket and reply to the team
- Fixes go to the client for approval (UAT) in the portal or straight from the email; a finished ticket can be reopened for 3 working days
- The client can close a ticket at any step. Done means your team finished it, Closed means the client ended it, and the SLA report counts them apart
- Requesters see only the projects they are linked to, and can add colleagues to a ticket's "People notified"

**In Bahasa Indonesia and English**
- The app, emails and exports; each person picks a language, and each organization sets the default

**For your team**
- A kanban board with drag-and-drop status changes, filters, search, a saved project filter and a reported-date range
- Replies and internal notes with a formatting toolbar; internal notes never reach clients, in the app or by email
- Attachments, and an audit log of every state change

**SLA you can defend**
- Targets per project and priority, in minutes, hours, working days or calendar days
- Business hours with holidays (Indonesian official holiday lists included), or a 24/7 clock per project; a client can have its own hours, and whoever creates a ticket can pick the other clock for it
- Put a ticket's SLA on hold and resume it, by the client or the team, with every hold in the ticket's log and the SLA report
- Clocks pause while the team waits on the client, and optionally while a fix is in UAT
- At-risk and breach alerts, and a Definition of Done per project that guards resolving a ticket
- Five priority levels, P0 to P4, with names and descriptions you can change
- SLA reports over any range of days: an Excel file for every project, and a PDF per project listing each ticket's times against its targets, with a summary and an SLA evaluation per priority

**Connected to your code**
- GitHub and GitLab repository webhooks, each with its own secret: a commit that names a ticket key shows on the ticket with the branches it reached
- A Definition of Done item can wait for the fix to reach a branch, and Git ticks it; Git never moves a ticket

**Notifications**
- A bell in the app and emails, switched on or off per event by each person
- Emails right away, hourly or daily; urgent items (P0, SLA, UAT) always go right away

**AI clients (MCP)**
- Staff connect Claude Code or another MCP client with a personal access token to search and read tickets, reply, add internal notes and change status, assignee or priority

**Security**
- Repeated wrong passwords are blocked per address and per account, and strangers guessing at an account can't lock its owner out of a browser they have signed in on
- The audit log is append-only; with a second database role, not even the app can rewrite it
- Hourly limits on the tickets, messages and uploads one person can send

**Easy to host**
- One binary with the web app built in, plus PostgreSQL
- Fonts and assets are self-hosted, so an install works without outside services

## Run SimDesk

You need PostgreSQL 18 and an SMTP server for emails (invites, password resets, notifications). Building needs Go 1.26+ (the go command downloads it automatically) and Node 22+.

**1. Build** the binary, with the web app inside it:

```sh
make build        # writes bin/simdesk
```

**2. Configure** with environment variables (every setting is documented in [`.env.example`](.env.example)). For production:

| Variable | Value |
|---|---|
| `APP_ENV` | `prod` |
| `APP_URL` | The address people open, e.g. `https://helpdesk.example.com` (used in email links). It must be `https://` |
| `HTTP_ADDR` | Where SimDesk listens, e.g. `127.0.0.1:8080` behind a proxy |
| `DATABASE_URL` | `postgres://user:password@localhost:5432/simdesk?sslmode=disable`. A database on another machine needs `sslmode=require` or `verify-full` |
| `MIGRATE_DATABASE_URL` | Optional: the role that owns the tables, for `simdesk migrate` only (see step 3). Don't set it for `simdesk serve` |
| `DATABASE_TLS` | Leave it unset. `off` allows a database on a private network without TLS |
| `COOKIE_SECURE` | Leave it unset. Production refuses `false` |
| `STORAGE_DIR` | An absolute path for uploaded attachments |
| `ENCRYPTION_KEY` | 32 random bytes, base64: `openssl rand -base64 32` |
| `SMTP_ADDR`, `SMTP_USER`, `SMTP_PASS`, `MAIL_FROM` | Your mail server and sender address |
| `TRUSTED_PROXIES` | The address of your HTTPS proxy or tunnel, e.g. `127.0.0.1/32`. Without it every visitor counts as the proxy, so one person's failed sign-ins block everyone's |

Production serves cookies over HTTPS only, so put SimDesk behind an HTTPS proxy or a tunnel (Caddy, nginx, Cloudflare Tunnel). Keep `ENCRYPTION_KEY` and `STORAGE_DIR` with your database backups: without the key, stored webhook secrets can't be read.

**3. Create the database schema and the first administrator.**

*Optional, but better for production:* give SimDesk two database roles. The one in `MIGRATE_DATABASE_URL` owns the tables and is used only by `simdesk migrate`. The one in `DATABASE_URL` runs the app and can add to the audit log but not change or delete what is in it, even if someone takes over the app. Create it once, connected as the owner or a superuser:

```sql
CREATE ROLE simdesk_app LOGIN PASSWORD 'another-password';
```

Set `DATABASE_URL` to `simdesk_app`, and give `MIGRATE_DATABASE_URL` (the owner) only to the `simdesk migrate` command. Keep it out of the settings `simdesk serve` runs with: whoever takes over the app can read those.

```sh
MIGRATE_DATABASE_URL='postgres://owner:password@localhost:5432/simdesk?sslmode=disable' simdesk migrate up
```

`migrate up` gives `simdesk_app` what it needs, every time you run it. With a single role SimDesk works the same, and logs a warning when it starts.

Then, either way:

```sh
simdesk migrate up
simdesk user create --role admin --email you@example.com --name "Your Name"
```

Creating the administrator from the command line closes first-run setup, so do it before the address is public. Without it, the first person to open the address goes through first-run setup and becomes the administrator. The administrator creates the first organization after signing in.

**4. Start** the web server and the background jobs (SLA clocks, emails, auto-close):

```sh
simdesk serve --worker
```

To load a year's Indonesian holidays into the business-hours calendar: `simdesk holidays load-preset --year 2027`.

**To update:** back up the database and `STORAGE_DIR`, build again, replace the binary, run `simdesk migrate up` and restart `simdesk serve --worker`.

**Updating from 1.1 or earlier:** the unreleased version after 1.1 needs a new, empty database. Its priorities and database schema changed in a way `simdesk migrate up` can't apply to an existing one.

**Updating from 1.0 to 1.1:**
- SimDesk now refuses to start in production with `COOKIE_SECURE=false`, an `APP_URL` without `https://`, or a database on another machine that may be reached without TLS. Check these before you restart.
- To add the restricted database role from step 3 to an existing install, create `simdesk_app`, point `DATABASE_URL` at it, and run `migrate up` with `MIGRATE_DATABASE_URL` set to the role you used until now. Nothing changes owner.
- Failed sign-ins move from the audit log to a table that keeps them for 90 days. To go back to the 1.0 binary, run `simdesk migrate down` three times first.

## Development

Requirements: Go 1.26+, Node 22+, Docker.

```sh
cp .env.example .env
make up        # Postgres + Mailpit, reachable from this computer only
make migrate   # database schema
make seed      # demo data; prints the dev password
make dev       # API on :8080, web on :5173
```

- App: http://localhost:5173
- Mail catcher: http://localhost:8025
- API docs: http://localhost:8080/api/docs

`make test` runs all tests (Docker is needed for the database tests), `make lint` the static checks. `make help` lists every target.

## Connect an AI client (MCP)

In SimDesk, open your menu › **MCP access**, make a personal access token (read only, or read and write), and add the server to your client, for example Claude Code:

```sh
claude mcp add --transport http simdesk https://helpdesk.example.com/api/mcp \
  --header "Authorization: Bearer simdesk_pat_…"
```

Making a token asks for your password, and SimDesk emails you about every new one. A token acts as you in the organization you made it in, until it expires or you revoke it. It keeps working after you reset your password, so if one may have leaked, revoke it on the same page.

## Stack

Go (chi, pgx, sqlc, River) · PostgreSQL 18 · React + TypeScript (Vite, TanStack, Tailwind) · OpenAPI 3

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) and the [Code of Conduct](CODE_OF_CONDUCT.md). Report security problems privately, as [SECURITY.md](SECURITY.md) describes. Changes per release are in [CHANGELOG.md](CHANGELOG.md).

## License

[AGPL-3.0](LICENSE). If you run a modified version as a service, you must share your changes.
