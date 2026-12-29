-- +goose Up

-- Owner, 29 Dec: a client can have working hours of its own, in the organization's time zone.
-- One row per open weekday, as in business_hours; a client without rows follows the
-- organization's. Holidays stay the organization's.
CREATE TABLE client_business_hours (
  organization_id uuid NOT NULL,
  client_id       uuid NOT NULL,
  weekday         smallint NOT NULL CHECK (weekday BETWEEN 0 AND 6),
  open_minute     smallint NOT NULL CHECK (open_minute >= 0),
  close_minute    smallint NOT NULL CHECK (close_minute <= 1440),
  CONSTRAINT client_business_hours_pkey PRIMARY KEY (client_id, weekday),
  CONSTRAINT client_business_hours_window CHECK (open_minute < close_minute),
  CONSTRAINT client_business_hours_client_id_fkey FOREIGN KEY (client_id, organization_id)
    REFERENCES clients (id, organization_id) ON DELETE CASCADE
);
CREATE INDEX client_business_hours_organization_idx ON client_business_hours (organization_id);

-- +goose Down
DROP TABLE client_business_hours;
