-- Online Bookings and Inbound Leads are back: the portal link derives who is a lead and who booked online, so the
-- customer columns and lead sources they read return. Rows are not restored (000024 dropped them).
CREATE TYPE customer_status AS ENUM ('active', 'inactive', 'lead', 'archived');

CREATE TABLE lead_sources (
    id   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL UNIQUE
);

ALTER TABLE customers
    ADD COLUMN first_name     text NOT NULL DEFAULT '',
    ADD COLUMN last_name      text NOT NULL DEFAULT '',
    ADD COLUMN top_note       text NOT NULL DEFAULT '',
    ADD COLUMN lead_source_id bigint REFERENCES lead_sources (id),
    ADD COLUMN booked_online  boolean NOT NULL DEFAULT false,
    ADD COLUMN status         customer_status NOT NULL DEFAULT 'active';
CREATE INDEX customers_lead_source_id_idx ON customers (lead_source_id);
CREATE INDEX customers_status_idx ON customers (status);
CREATE INDEX customers_booked_online_idx ON customers (id) WHERE booked_online;
