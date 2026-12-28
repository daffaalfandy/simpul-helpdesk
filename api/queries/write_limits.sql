-- How much one person wrote since @since, and when the first of it was: the hourly limits.

-- name: RecentTickets :one
SELECT count(*)::int AS made, coalesce(min(created_at), now())::timestamptz AS oldest
FROM tickets
WHERE organization_id = @organization_id AND created_by = @user_id AND created_at > @since;

-- name: RecentMessages :one
SELECT count(*)::int AS made, coalesce(min(m.created_at), now())::timestamptz AS oldest
FROM ticket_messages m
JOIN tickets t ON t.id = m.ticket_id
WHERE t.organization_id = @organization_id AND m.author_id = @user_id AND m.created_at > @since;

-- name: RecentUploads :one
-- Uploads belong to no organization until a ticket or message links them.
SELECT count(*)::int AS made, coalesce(min(created_at), now())::timestamptz AS oldest
FROM attachments
WHERE uploaded_by = @user_id AND created_at > @since;
