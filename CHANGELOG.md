# Changelog

All notable changes to SimDesk are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [2.0.0] - 2026-12-29

**This version needs a new, empty database.** Databases made by 1.1.0 or earlier can't be updated: `simdesk migrate up` would report success and leave the old rules in place.

### Added

- Clients can close a ticket in the portal at any step, with a confirmation first. A closed ticket is final: nobody can reopen, change or reply to it. The support team and the client's other people on the ticket are notified.
- Bahasa Indonesia, next to English, for the app, emails and exports. Each person picks a language in the account menu or on the sign-in page. Settings › General sets the default for everyone else, invitations and emails to a client's contact person; it starts as Bahasa Indonesia.
- A fifth priority level. Priorities now run from P0 (most urgent) to P4: the old P1 is P0, P2 is P1, P3 is P2 and P4 is P3. The new P4 is for cosmetic issues, with 1 working day to respond and 10 to fix by default. AI clients using the MCP server set priorities with the new codes.
- Anyone on a ticket, client or support team, can put its SLA on hold and resume it. A hold stops the first response and resolution clocks until someone resumes them or the ticket is done or closed. Staff give a reason, which the client sees. The other side is notified.
- A client can have working hours of its own (Settings › Clients). Its SLA times, test deadlines and reopen window follow them. Without its own hours a client follows the organisation's, as before.
- Whoever creates a ticket picks the hours its SLA counts: working hours or 24 hours. The project's usual clock is preselected, and the choice can't be changed after the ticket is created. On 24 hours, a target of 2 working days becomes 2 full days.
- Clients see an activity log on their tickets in the portal, without the team's internal work.
- The SLA report shows how many tickets were on hold and for how long, on the page and in the Excel file.
- The SLA report counts tickets the team finished (Done) apart from tickets the client ended (Closed), on the page, in the Excel file and in the PDFs.

### Changed

- The status says who finished a ticket. Done, called Resolved before, means the support team finished it, also when the client approved the test. Closed means the client ended it; agents can't set it.
- A finished ticket no longer closes by itself after 3 working days. It stays Done and takes replies, and an agent can reopen it at any time. The client can still reopen it for 3 working days.
- The SLA report covers any range of days instead of whole months, on the page, in the Excel file and in the PDFs.
- A project's SLA report PDF lists every ticket with its first response and completion times, the minutes used and how far each was from its target. A summary and an SLA evaluation per priority follow. It replaces the figures and the table per priority at the top; the report page keeps those.
- Priority names and descriptions can be left empty to use the built-in text, which everyone reads in their own language.
- The activity log shows every action on a ticket. Followers added or removed and Definition of Done items ticked or cleared were recorded but not shown; they now show on existing tickets too.

### Fixed

- Reopening a ticket in the portal now shows its confirmation message.

## [1.1.0] - 2026-12-28

See "Updating from 1.0" in the README before you update: some settings that 1.0 accepted now stop startup in production.

### Added

- Contributing guide, code of conduct, security policy and this changelog.
- Ticket descriptions and messages take dropped files, and pasted or dropped screenshots show in the text. Emails say how many attachments a message has instead of showing them; the MCP server names inline images so a model can read them with `read_attachment`.
- Holidays can be imported from a CSV file (date and name per line), with a preview of what each row adds or renames.

### Changed

- UAT auto-approve can wait 1, 2, 3, 4 or 5 working days (was 3 or 5), or never.
- The development Postgres and Mailpit listen on this computer only (`127.0.0.1`), no longer on the whole network.

### Security

- Hourly limits per person: 30 tickets and 120 messages for requesters, 300 and 600 for staff (AI clients included), 200 uploads for everyone. Past them SimDesk answers "too many requests" until the hour passes.
- Database queries, locks and idle transactions have time limits, so a slow one can't hold a connection forever.
- SimDesk can run as a restricted database role that can't change or delete audit log entries: set `MIGRATE_DATABASE_URL` to the owner, and `simdesk migrate up` grants the role in `DATABASE_URL` what it needs. With one role it logs a warning in production.
- The database itself refuses a requester or follower of another client, and an assignee from another organization, on a ticket.
- Failed sign-ins are kept for 90 days in a table of their own. The ones recorded so far move there from the audit log, which keeps its entries (with IP addresses) for good.
- Making a personal access token asks for your password, and you get an email about every new one. A stolen session can no longer be turned into a token that outlives it.
- New passwords can't be a common one, a single repeated character, or the account's own email address. Existing passwords keep working.
- Someone who knows an email address can no longer keep its owner out by guessing passwords. A browser where the owner signed in or reset their password before has its own limit; everyone else shares limits per address and per account.
- Production refuses to start with `COOKIE_SECURE=false`, an `APP_URL` without `https://`, or a database on another machine that may be reached without TLS. `DATABASE_TLS=off` allows the last one on a private network.
- A warning in the log when a proxy that isn't in `TRUSTED_PROXIES` forwards requests: every visitor would share its sign-in limit.
- Built with Go 1.26.12 and `golang.org/x/net` 0.65.0, which fix denial-of-service bugs in HTTP header and multipart parsing.

## [1.0.0] - 2026-11-23

First release.

### Added

- Several vendor organizations per install, each with its own clients, projects, tickets and settings; roles per organization and administrators across the whole install. The first administrator comes from first-run setup or `simdesk user create`.
- Client portal: report incidents and service requests from the catalogue, follow and reply to tickets, approve fixes (UAT) in the portal or from the email, and reopen within 3 working days before a ticket closes by itself. Requesters see only the projects they are linked to and can add colleagues under "People notified".
- Agent board with drag-and-drop status changes, filters, search, a saved project filter and a reported-date range. Replies and internal notes with a formatting toolbar (stored as Markdown), attachments, and an audit log of every state change.
- SLA per project and priority, in minutes, hours, working days or calendar days. Business hours with holidays (Indonesian official lists for 2026 and 2027) or a 24/7 clock; clocks pause while waiting on the client and optionally during UAT; at-risk and breach alerts.
- Definition of Done per project that guards resolving a ticket, or serves as guidance only, with an optional "code reached a branch" item that Git ticks.
- GitHub and GitLab repository webhooks with a secret per repository: a commit that names a ticket key shows on the ticket with the branches it reached. Git never changes a ticket's status.
- Notifications in the app and by email, switched per event by each person, sent right away, hourly or daily; urgent items (P1, SLA, UAT) always go right away.
- SLA reports per project over a range of months, with an Excel file and a PDF per project.
- MCP server for AI clients, with personal access tokens (read only, or read and write).
- Settings: organization name, logo, ticket prefix and time zone; members and roles with emailed invites; requesters invited on each client.
- One binary with the web app built in, plus PostgreSQL 18. Fonts and assets are self-hosted.

[Unreleased]: https://github.com/daffaalfandy/simpul-helpdesk/compare/v2.0.0...HEAD
[2.0.0]: https://github.com/daffaalfandy/simpul-helpdesk/compare/v1.1.0...v2.0.0
[1.1.0]: https://github.com/daffaalfandy/simpul-helpdesk/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/daffaalfandy/simpul-helpdesk/releases/tag/v1.0.0
