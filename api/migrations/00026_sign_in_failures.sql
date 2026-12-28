-- +goose Up

-- Security audit, 28 Dec (owner: keep 90 days, move the old ones). Failed sign-ins carry IP
-- addresses, anyone can cause them, and the audit log keeps its entries for good. They get a table
-- of their own that auth_purge empties. user_id is NULL when no account has the email typed.
CREATE TABLE sign_in_failures (
  id         uuid PRIMARY KEY DEFAULT uuidv7(),
  at         timestamptz NOT NULL DEFAULT now(),
  user_id    uuid CONSTRAINT sign_in_failures_user_id_fkey REFERENCES users (id) ON DELETE CASCADE,
  ip         inet,
  request_id text
);
CREATE INDEX sign_in_failures_at_idx ON sign_in_failures (at);
CREATE INDEX sign_in_failures_user_idx ON sign_in_failures (user_id, at) WHERE user_id IS NOT NULL;

-- The one time entries leave the audit log. It records how many did.
ALTER TABLE audit_log DISABLE TRIGGER audit_log_no_update_delete;
WITH moved AS (
  DELETE FROM audit_log WHERE action = 'auth.login_failed'
  RETURNING at, target_id, ip, request_id
), kept AS (
  INSERT INTO sign_in_failures (at, user_id, ip, request_id)
  SELECT m.at, u.id, m.ip, m.request_id FROM moved m LEFT JOIN users u ON u.id = m.target_id
  RETURNING 1
)
INSERT INTO audit_log (actor_kind, actor_name, action, data)
SELECT 'system', 'migration', 'auth.login_failures_moved', jsonb_build_object('count', count(*)) FROM kept
HAVING count(*) > 0;
ALTER TABLE audit_log ENABLE TRIGGER audit_log_no_update_delete;

-- +goose Down
INSERT INTO audit_log (at, actor_kind, actor_name, action, target_type, target_id, ip, request_id)
SELECT f.at, 'system', u.name, 'auth.login_failed', CASE WHEN u.id IS NOT NULL THEN 'user' END, u.id, f.ip, f.request_id
FROM sign_in_failures f LEFT JOIN users u ON u.id = f.user_id;
DROP TABLE sign_in_failures;
