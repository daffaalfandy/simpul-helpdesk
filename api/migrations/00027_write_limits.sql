-- +goose Up

-- Security audit, 28 Dec: tickets, messages and uploads are limited per person and hour. Each one
-- counts that person's latest.
CREATE INDEX tickets_created_by_idx ON tickets (created_by, created_at);
CREATE INDEX ticket_messages_author_idx ON ticket_messages (author_id, created_at);
CREATE INDEX attachments_uploaded_by_idx ON attachments (uploaded_by, created_at);

-- +goose Down
DROP INDEX attachments_uploaded_by_idx;
DROP INDEX ticket_messages_author_idx;
DROP INDEX tickets_created_by_idx;
