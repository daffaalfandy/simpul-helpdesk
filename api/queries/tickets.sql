-- Scoped queries take the organization (always), scope_client_id and scope_requester_id
-- (requesters: their client, and there the tickets they reported or of a project they are linked
-- to) and scope_agent_id (agents: their assigned clients and tickets); all are NULL for
-- supervisors and admins. Only internal/tickets/access.go sets them.

-- name: NextTicketNumber :one
SELECT nextval('ticket_number_seq')::bigint;

-- name: CreateTicket :one
INSERT INTO tickets (organization_id, number, key, type, status, priority, channel, client_id, requester_id,
                     assignee_id, created_by, project_id, catalog_item_id, subject, description, sla_snapshot)
VALUES (@organization_id, @number, @key, @type, @status, @priority, @channel, @client_id, @requester_id,
        sqlc.narg(assignee_id), @created_by, @project_id, sqlc.narg(catalog_item_id), @subject, @description,
        @sla_snapshot)
RETURNING id, created_at;

-- name: ListTickets :many
-- Newest first. before pages by id (uuidv7, so creation order). search_key matches a key
-- exactly; search_pattern is an escaped ILIKE pattern over the subject and the client name.
-- project_ids is staff's saved project filter (empty: every project; requesters always empty).
-- created_from and created_before (excluded) keep the tickets reported in between; null is open.
SELECT t.id, t.key, t.type, t.status, t.priority, t.subject, t.created_at, t.updated_at, t.resolved_at,
       t.client_id, c.name AS client_name, t.requester_id, r.name AS requester_name,
       t.assignee_id, a.name AS assignee_name
FROM tickets t
JOIN clients c ON c.id = t.client_id
JOIN users r ON r.id = t.requester_id
LEFT JOIN users a ON a.id = t.assignee_id
WHERE t.organization_id = @organization_id
  AND (sqlc.narg(scope_client_id)::uuid IS NULL OR t.client_id = sqlc.narg(scope_client_id)::uuid)
  AND (sqlc.narg(scope_requester_id)::uuid IS NULL
       OR t.requester_id = sqlc.narg(scope_requester_id)::uuid
       OR EXISTS (SELECT 1 FROM requester_projects rp
                  WHERE rp.user_id = sqlc.narg(scope_requester_id)::uuid AND rp.project_id = t.project_id))
  AND (sqlc.narg(scope_agent_id)::uuid IS NULL
       OR EXISTS (SELECT 1 FROM client_agents ca
                  WHERE ca.client_id = t.client_id AND ca.user_id = sqlc.narg(scope_agent_id)::uuid)
       OR t.assignee_id = sqlc.narg(scope_agent_id)::uuid)
  AND t.status = ANY(@statuses::text[])
  AND (coalesce(cardinality(@project_ids::uuid[]), 0) = 0 OR t.project_id = ANY(@project_ids::uuid[]))
  AND (sqlc.narg(client_id)::uuid IS NULL OR t.client_id = sqlc.narg(client_id)::uuid)
  AND (sqlc.narg(assignee_id)::uuid IS NULL OR t.assignee_id = sqlc.narg(assignee_id)::uuid)
  AND (NOT @unassigned::boolean OR t.assignee_id IS NULL)
  AND (sqlc.narg(search_pattern)::text IS NULL
       OR t.key = sqlc.narg(search_key)::text
       OR t.subject ILIKE sqlc.narg(search_pattern)::text
       OR c.name ILIKE sqlc.narg(search_pattern)::text)
  AND (sqlc.narg(created_from)::timestamptz IS NULL OR t.created_at >= sqlc.narg(created_from)::timestamptz)
  AND (sqlc.narg(created_before)::timestamptz IS NULL OR t.created_at < sqlc.narg(created_before)::timestamptz)
  AND (sqlc.narg(before)::uuid IS NULL OR t.id < sqlc.narg(before)::uuid)
ORDER BY t.id DESC
LIMIT @row_limit;

-- name: GetTicket :one
SELECT t.id, t.organization_id, t.key, t.type, t.status, t.priority, t.channel, t.subject, t.description, t.sla_snapshot,
       t.first_response_at, t.resolved_at, t.closed_at, t.created_at, t.updated_at, t.sla_held_since,
       t.client_id, c.name AS client_name,
       t.requester_id, r.name AS requester_name, r.job_title AS requester_job_title,
       t.assignee_id, a.name AS assignee_name,
       t.created_by, cb.name AS created_by_name, cb.role AS created_by_role,
       t.project_id, p.name AS project_name,
       t.catalog_item_id, ci.name AS catalog_item_name,
       t.status_changed_at, p.dod_config, p.dod_mandatory, p.allow_ticket_override,
       (p.repository_id IS NOT NULL)::boolean AS has_repository,
       o.config AS dod_override, o.reason AS dod_override_reason
FROM tickets t
JOIN clients c ON c.id = t.client_id
JOIN users r ON r.id = t.requester_id
JOIN users cb ON cb.id = t.created_by
LEFT JOIN users a ON a.id = t.assignee_id
JOIN projects p ON p.id = t.project_id
LEFT JOIN catalog_items ci ON ci.id = t.catalog_item_id
LEFT JOIN ticket_dod_overrides o ON o.ticket_id = t.id
WHERE t.key = @key
  AND t.organization_id = @organization_id
  AND (sqlc.narg(scope_client_id)::uuid IS NULL OR t.client_id = sqlc.narg(scope_client_id)::uuid)
  AND (sqlc.narg(scope_requester_id)::uuid IS NULL
       OR t.requester_id = sqlc.narg(scope_requester_id)::uuid
       OR EXISTS (SELECT 1 FROM requester_projects rp
                  WHERE rp.user_id = sqlc.narg(scope_requester_id)::uuid AND rp.project_id = t.project_id))
  AND (sqlc.narg(scope_agent_id)::uuid IS NULL
       OR EXISTS (SELECT 1 FROM client_agents ca
                  WHERE ca.client_id = t.client_id AND ca.user_id = sqlc.narg(scope_agent_id)::uuid)
       OR t.assignee_id = sqlc.narg(scope_agent_id)::uuid);

-- name: GetTicketForUpdate :one
-- Locks the ticket only; the project's Definition of Done and the override are read as they are.
SELECT t.id, t.organization_id, t.key, t.type, t.status, t.priority, t.client_id, t.project_id, t.requester_id,
       t.assignee_id, a.name AS assignee_name, t.first_response_at, t.resolved_at, t.status_changed_at, t.sla_held_since,
       p.dod_config, p.dod_mandatory, p.allow_ticket_override, p.repository_id,
       o.config AS dod_override, o.reason AS dod_override_reason
FROM tickets t
LEFT JOIN users a ON a.id = t.assignee_id
JOIN projects p ON p.id = t.project_id
LEFT JOIN ticket_dod_overrides o ON o.ticket_id = t.id
WHERE t.key = @key
  AND t.organization_id = @organization_id
  AND (sqlc.narg(scope_client_id)::uuid IS NULL OR t.client_id = sqlc.narg(scope_client_id)::uuid)
  AND (sqlc.narg(scope_requester_id)::uuid IS NULL
       OR t.requester_id = sqlc.narg(scope_requester_id)::uuid
       OR EXISTS (SELECT 1 FROM requester_projects rp
                  WHERE rp.user_id = sqlc.narg(scope_requester_id)::uuid AND rp.project_id = t.project_id))
  AND (sqlc.narg(scope_agent_id)::uuid IS NULL
       OR EXISTS (SELECT 1 FROM client_agents ca
                  WHERE ca.client_id = t.client_id AND ca.user_id = sqlc.narg(scope_agent_id)::uuid)
       OR t.assignee_id = sqlc.narg(scope_agent_id)::uuid)
FOR UPDATE OF t;

-- name: UpdateTicketStatus :exec
-- resolved keeps the first resolve time; leaving resolved clears it (tickets_resolved_at).
-- closed is set exactly while the ticket is closed (tickets_closed_at).
UPDATE tickets
SET status = @status,
    resolved_at = CASE WHEN @resolved::boolean THEN coalesce(resolved_at, now()) END,
    closed_at = CASE WHEN @closed::boolean THEN coalesce(closed_at, now()) END
WHERE id = @id;

-- name: HoldTicketSLA :exec
-- The same instant as the hold's audit entry: both are the transaction's start.
UPDATE tickets SET sla_held_since = now() WHERE id = @id;

-- name: EndTicketSLAHold :execrows
UPDATE tickets SET sla_held_since = NULL WHERE id = @id AND sla_held_since IS NOT NULL;

-- name: UpdateTicketAssignee :exec
-- One statement, so the assignee CHECKs never see a half-done change.
UPDATE tickets SET assignee_id = sqlc.narg(assignee_id), status = @status WHERE id = @id;

-- name: UpdateTicketPriority :exec
UPDATE tickets SET priority = @priority WHERE id = @id;

-- name: MarkTicketFirstResponse :execrows
UPDATE tickets SET first_response_at = now() WHERE id = @id AND first_response_at IS NULL;

-- name: TouchTicket :exec
-- Public activity only: requesters see updated_at, so internal notes must not move it.
UPDATE tickets SET updated_at = now() WHERE id = @id;

-- name: CreateTicketMessage :one
INSERT INTO ticket_messages (ticket_id, author_id, visibility, body)
VALUES (@ticket_id, @author_id, @visibility, @body)
RETURNING id, created_at;

-- name: ListTicketMessages :many
-- visibility NULL lists every message; requesters pass 'public'.
SELECT m.id, m.visibility, m.body, m.created_at, m.author_id, u.name AS author_name,
       u.role AS author_role, u.job_title AS author_job_title
FROM ticket_messages m
JOIN users u ON u.id = m.author_id
WHERE m.ticket_id = @ticket_id
  AND (sqlc.narg(visibility)::text IS NULL OR m.visibility = sqlc.narg(visibility)::text)
ORDER BY m.created_at, m.id;

-- name: InsertSeedTicket :one
-- Seed only: explicit number, status and times. Returns no row if the key exists.
INSERT INTO tickets (organization_id, number, key, type, status, priority, channel, client_id, requester_id, assignee_id,
                     created_by, project_id, catalog_item_id, subject, description, sla_snapshot,
                     first_response_at, resolved_at, closed_at, status_changed_at, created_at, updated_at)
VALUES (@organization_id, @number, @key, @type, @status, @priority, @channel, @client_id, @requester_id, sqlc.narg(assignee_id),
        @created_by, @project_id, sqlc.narg(catalog_item_id), @subject, @description, @sla_snapshot,
        sqlc.narg(first_response_at), sqlc.narg(resolved_at), sqlc.narg(closed_at), @status_changed_at,
        @created_at, @updated_at)
ON CONFLICT (key) DO NOTHING
RETURNING id;

-- name: InsertSeedMessage :exec
-- Seed only.
INSERT INTO ticket_messages (id, ticket_id, author_id, visibility, body, created_at)
VALUES (@id, @ticket_id, @author_id, @visibility, @body, @created_at);

-- name: SetTicketNumberFloor :exec
-- Seed only: continue numbering after the highest seeded ticket.
SELECT setval('ticket_number_seq', (SELECT max(number) FROM tickets));

-- name: GetLatestPublicStaffMessage :one
-- The team's latest public reply: what a "question for you" or a test request quotes, and the
-- test instructions the portal shows. tickets.LatestStaffReply is the only caller.
SELECT m.id, m.body
FROM ticket_messages m
JOIN users u ON u.id = m.author_id
WHERE m.ticket_id = @ticket_id AND m.visibility = @visibility AND u.role <> @requester_role
ORDER BY m.created_at DESC, m.id DESC
LIMIT 1;

-- name: FindTicketOrganization :one
-- The organization a ticket key belongs to, when the user could work there (an administrator,
-- or a member): an email link to a ticket of another organization offers to switch.
SELECT t.organization_id
FROM tickets t
JOIN users u ON u.id = @user_id
WHERE t.key = @key
  AND (u.role = @admin_role
       OR EXISTS (SELECT 1 FROM organization_members m WHERE m.user_id = u.id AND m.organization_id = t.organization_id));
