-- +goose Up

-- Owner, 29 Dec: people can put a ticket's SLA on hold and resume it. sla_held_since is set while
-- the hold lasts; who did it, when and why is in the audit log, which the SLA engine replays.
-- A done ticket is never on hold: resolving ends it.
ALTER TABLE tickets
  ADD COLUMN sla_held_since timestamptz,
  ADD CONSTRAINT tickets_sla_hold_open CHECK (sla_held_since IS NULL OR status NOT IN ('resolved', 'closed'));

-- Time spent in finished holds, on the resolution clock's own hours, for the SLA report.
ALTER TABLE ticket_sla
  ADD COLUMN held_ms bigint NOT NULL DEFAULT 0 CONSTRAINT ticket_sla_held_ms_check CHECK (held_ms >= 0);

-- +goose Down
ALTER TABLE ticket_sla DROP COLUMN held_ms;
ALTER TABLE tickets DROP CONSTRAINT tickets_sla_hold_open, DROP COLUMN sla_held_since;
