-- Restores the structure as it was after 000022; the rows are not restored.
CREATE TYPE email_status AS ENUM ('unconfirmed', 'confirmed', 'cancelled');
CREATE TYPE email_type AS ENUM (
    'welcome', 'invoice', 'estimate', 'appointment_confirmation', 'appointment_reminder', 'payment_receipt',
    'review_request'
);

CREATE TABLE system_emails (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id bigint NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    email       text NOT NULL,
    email_type  email_type NOT NULL,
    status      email_status NOT NULL DEFAULT 'unconfirmed',
    sent_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX system_emails_customer_id_idx ON system_emails (customer_id);
CREATE INDEX system_emails_sent_at_idx ON system_emails (sent_at, id);
CREATE INDEX system_emails_status_idx ON system_emails (status);

CREATE TABLE materials (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text NOT NULL UNIQUE,
    epa_reg_no text
);

CREATE TABLE job_materials (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    job_id      bigint NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    material_id bigint NOT NULL REFERENCES materials (id),
    qty         numeric(12, 3) NOT NULL CONSTRAINT job_materials_qty_chk CHECK (qty > 0),
    device      text
);
CREATE INDEX job_materials_job_id_idx ON job_materials (job_id);
CREATE INDEX job_materials_material_id_idx ON job_materials (material_id);

CREATE TABLE devices (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    location_id bigint NOT NULL REFERENCES service_locations (id) ON DELETE CASCADE,
    name        text NOT NULL DEFAULT '',
    barcode     text NOT NULL DEFAULT '',
    device_type text NOT NULL,
    area        text NOT NULL DEFAULT '',
    latitude    numeric(9, 6) CONSTRAINT devices_latitude_chk CHECK (latitude BETWEEN -90 AND 90),
    longitude   numeric(9, 6) CONSTRAINT devices_longitude_chk CHECK (longitude BETWEEN -180 AND 180),
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT devices_coordinate_chk CHECK ((latitude IS NULL) = (longitude IS NULL))
);
CREATE INDEX devices_location_id_idx ON devices (location_id);

CREATE TABLE job_device_checks (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    job_id         bigint NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    device_id      bigint NOT NULL REFERENCES devices (id),
    checked_in_at  timestamptz,
    checked_out_at timestamptz,
    status         text NOT NULL DEFAULT '',
    activity       text NOT NULL DEFAULT '',
    notes          text NOT NULL DEFAULT '',
    assigned_to    bigint REFERENCES users (id),
    CONSTRAINT job_device_checks_times_chk CHECK (checked_out_at IS NULL OR checked_in_at IS NULL OR checked_out_at >= checked_in_at)
);
CREATE INDEX job_device_checks_job_id_idx ON job_device_checks (job_id);
CREATE INDEX job_device_checks_device_id_idx ON job_device_checks (device_id);
CREATE INDEX job_device_checks_assigned_to_idx ON job_device_checks (assigned_to);

CREATE TYPE document_status AS ENUM ('draft', 'sent', 'signed');

CREATE TABLE document_types (
    id   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL UNIQUE
);

CREATE TABLE documents (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    document_number  text NOT NULL UNIQUE,
    document_type_id bigint NOT NULL REFERENCES document_types (id),
    customer_id      bigint NOT NULL REFERENCES customers (id),
    created_by       bigint REFERENCES users (id),
    status           document_status NOT NULL DEFAULT 'draft',
    created_at       timestamptz NOT NULL DEFAULT now(),
    deleted_at       timestamptz
);
CREATE INDEX documents_document_type_id_idx ON documents (document_type_id);
CREATE INDEX documents_customer_id_idx ON documents (customer_id);
CREATE INDEX documents_created_by_idx ON documents (created_by);
CREATE INDEX documents_created_at_idx ON documents (created_at, id);
CREATE INDEX documents_active_created_at_idx ON documents (created_at, id) WHERE deleted_at IS NULL;
CREATE INDEX documents_status_idx ON documents (status);
CREATE INDEX documents_document_number_trgm_idx ON documents USING gin (document_number gin_trgm_ops);
