-- +goose Up

-- Security audit, 28 Dec: the database itself refuses people of another client or organization on
-- a ticket. The service layer always did; a bug there must not be enough to cross over.

-- The requester belongs to the ticket's client (only requesters carry a client_id).
ALTER TABLE tickets
  ADD CONSTRAINT tickets_id_client_key UNIQUE (id, client_id),
  DROP CONSTRAINT tickets_requester_id_fkey,
  ADD CONSTRAINT tickets_requester_id_fkey FOREIGN KEY (requester_id, client_id)
    REFERENCES users (id, client_id) ON DELETE RESTRICT;

-- So do the colleagues following it, and whoever added them (only client staff can).
ALTER TABLE ticket_watchers ADD COLUMN client_id uuid;
UPDATE ticket_watchers w SET client_id = t.client_id FROM tickets t WHERE t.id = w.ticket_id;
ALTER TABLE ticket_watchers
  ALTER COLUMN client_id SET NOT NULL,
  DROP CONSTRAINT ticket_watchers_ticket_id_fkey,
  ADD CONSTRAINT ticket_watchers_ticket_id_fkey FOREIGN KEY (ticket_id, client_id)
    REFERENCES tickets (id, client_id) ON DELETE CASCADE,
  DROP CONSTRAINT ticket_watchers_user_id_fkey,
  ADD CONSTRAINT ticket_watchers_user_id_fkey FOREIGN KEY (user_id, client_id)
    REFERENCES users (id, client_id) ON DELETE CASCADE,
  DROP CONSTRAINT ticket_watchers_added_by_fkey,
  ADD CONSTRAINT ticket_watchers_added_by_fkey FOREIGN KEY (added_by, client_id)
    REFERENCES users (id, client_id) ON DELETE RESTRICT;

-- An assignee works in the ticket's organization when the ticket is given to them: an
-- administrator, or a member. A foreign key can't say this: administrators have no membership,
-- and someone who leaves keeps the done tickets they worked on.
-- +goose StatementBegin
CREATE FUNCTION tickets_assignee_in_organization() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'UPDATE' AND NEW.assignee_id = OLD.assignee_id AND NEW.organization_id = OLD.organization_id THEN
    RETURN NEW;
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM users u
    WHERE u.id = NEW.assignee_id
      AND (u.role = 'admin'
           OR EXISTS (SELECT 1 FROM organization_members m
                      WHERE m.user_id = u.id AND m.organization_id = NEW.organization_id))) THEN
    RAISE EXCEPTION 'the assignee does not work in the organization of the ticket'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'tickets_assignee_in_organization';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER tickets_assignee_in_organization BEFORE INSERT OR UPDATE OF assignee_id, organization_id ON tickets
FOR EACH ROW WHEN (NEW.assignee_id IS NOT NULL) EXECUTE FUNCTION tickets_assignee_in_organization();

-- +goose Down
DROP TRIGGER tickets_assignee_in_organization ON tickets;
DROP FUNCTION tickets_assignee_in_organization();
ALTER TABLE ticket_watchers
  DROP CONSTRAINT ticket_watchers_added_by_fkey,
  ADD CONSTRAINT ticket_watchers_added_by_fkey FOREIGN KEY (added_by) REFERENCES users (id) ON DELETE RESTRICT,
  DROP CONSTRAINT ticket_watchers_user_id_fkey,
  ADD CONSTRAINT ticket_watchers_user_id_fkey FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
  DROP CONSTRAINT ticket_watchers_ticket_id_fkey,
  ADD CONSTRAINT ticket_watchers_ticket_id_fkey FOREIGN KEY (ticket_id) REFERENCES tickets (id) ON DELETE CASCADE,
  DROP COLUMN client_id;
ALTER TABLE tickets
  DROP CONSTRAINT tickets_requester_id_fkey,
  ADD CONSTRAINT tickets_requester_id_fkey FOREIGN KEY (requester_id) REFERENCES users (id) ON DELETE RESTRICT,
  DROP CONSTRAINT tickets_id_client_key;
