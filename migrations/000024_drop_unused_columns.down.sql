-- Restores the structure as it was after 000023; the rows are not restored.
DROP INDEX billing_documents_active_type_date_idx;
DROP INDEX jobs_active_scheduled_idx;

CREATE TYPE signature_status AS ENUM ('draft', 'pending', 'signed', 'declined');
CREATE TYPE customer_status AS ENUM ('active', 'inactive', 'lead', 'archived');

CREATE TABLE users (
    id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    full_name text NOT NULL,
    email     text NOT NULL UNIQUE
);
CREATE TABLE lead_sources (
    id   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL UNIQUE
);
CREATE TABLE payment_terms (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name        text NOT NULL UNIQUE,
    description text NOT NULL DEFAULT ''
);
CREATE TABLE invoice_tags (
    id   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL UNIQUE
);
CREATE TABLE job_tags (
    id   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL UNIQUE
);
CREATE TABLE tax_rates (
    id     bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name   text NOT NULL UNIQUE,
    rate   numeric(5, 2) NOT NULL CONSTRAINT tax_rates_rate_chk CHECK (rate >= 0 AND rate <= 100),
    active boolean NOT NULL DEFAULT true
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

ALTER TABLE jobs
    ADD COLUMN assigned_to    bigint REFERENCES users (id),
    ADD COLUMN in_work_pool   boolean NOT NULL DEFAULT false,
    ADD COLUMN tax_amount     numeric(12, 2) NOT NULL DEFAULT 0 CONSTRAINT jobs_tax_amount_chk CHECK (tax_amount >= 0),
    ADD COLUMN lead_source_id bigint REFERENCES lead_sources (id);
CREATE INDEX jobs_assigned_to_idx ON jobs (assigned_to);
CREATE INDEX jobs_lead_source_id_idx ON jobs (lead_source_id);
CREATE INDEX jobs_active_scheduled_idx ON jobs (scheduled_at, id) WHERE deleted_at IS NULL AND NOT in_work_pool;

ALTER TABLE billing_documents DROP CONSTRAINT billing_documents_estimate_chk;
ALTER TABLE billing_documents
    ADD COLUMN discount         numeric(12, 2) NOT NULL DEFAULT 0,
    ADD COLUMN payment_terms_id bigint REFERENCES payment_terms (id),
    ADD COLUMN signature_status signature_status NOT NULL DEFAULT 'draft',
    ADD COLUMN frequency_label  text NOT NULL DEFAULT '',
    ADD COLUMN created_by       bigint REFERENCES users (id),
    ADD COLUMN archived_at      timestamptz;
ALTER TABLE billing_documents
    ADD CONSTRAINT billing_documents_estimate_chk CHECK (
        parent_type = 'invoice'
        OR (job_id IS NULL AND payment_terms_id IS NULL AND discount = 0));
CREATE INDEX billing_documents_payment_terms_id_idx ON billing_documents (payment_terms_id);
CREATE INDEX billing_documents_created_by_idx ON billing_documents (created_by);
CREATE INDEX billing_documents_active_type_date_idx ON billing_documents (parent_type, document_date, id)
    WHERE deleted_at IS NULL AND archived_at IS NULL;

CREATE TABLE credits (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id   bigint NOT NULL REFERENCES customers (id),
    amount        numeric(12, 2) NOT NULL,
    method_type   payment_method_type NOT NULL,
    method_detail text NOT NULL DEFAULT '',
    credit_date   date NOT NULL,
    created_by    bigint REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX credits_customer_id_idx ON credits (customer_id);
CREATE INDEX credits_created_by_idx ON credits (created_by);
CREATE INDEX credits_date_idx ON credits (credit_date, id);

ALTER TABLE payments ALTER COLUMN invoice_id DROP NOT NULL;
ALTER TABLE payments
    ADD COLUMN credit_id   bigint REFERENCES credits (id),
    ADD COLUMN received_by bigint REFERENCES users (id),
    ADD CONSTRAINT payments_target_chk CHECK (num_nonnulls(invoice_id, credit_id) = 1);
CREATE INDEX payments_credit_id_idx ON payments (credit_id);
CREATE INDEX payments_received_by_idx ON payments (received_by);

CREATE TABLE customer_payment_methods (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id bigint NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    processor   text NOT NULL CONSTRAINT customer_payment_methods_processor_chk CHECK (processor IN ('stripe', 'square')),
    last4       char(4) NOT NULL,
    exp_month   smallint NOT NULL CONSTRAINT customer_payment_methods_exp_month_chk CHECK (exp_month BETWEEN 1 AND 12),
    exp_year    smallint NOT NULL,
    is_default  boolean NOT NULL DEFAULT false
);
CREATE INDEX customer_payment_methods_customer_id_idx ON customer_payment_methods (customer_id);
CREATE UNIQUE INDEX customer_payment_methods_default_idx ON customer_payment_methods (customer_id) WHERE is_default;

CREATE TABLE credit_applications (
    id                  bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    credit_id           bigint NOT NULL REFERENCES credits (id),
    invoice_id          bigint NOT NULL,
    invoice_parent_type document_parent_type NOT NULL GENERATED ALWAYS AS ('invoice'::document_parent_type) STORED,
    amount              numeric(12, 2) NOT NULL CONSTRAINT credit_applications_amount_chk CHECK (amount > 0),
    applied_on          date NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT credit_applications_invoice_id_fkey FOREIGN KEY (invoice_id, invoice_parent_type)
        REFERENCES billing_documents (id, parent_type)
);
CREATE INDEX credit_applications_credit_id_idx ON credit_applications (credit_id);
CREATE INDEX credit_applications_invoice_id_idx ON credit_applications (invoice_id);
CREATE INDEX credit_applications_applied_on_idx ON credit_applications (applied_on, id);

CREATE TABLE invoice_tax_lines (
    invoice_id          bigint NOT NULL,
    invoice_parent_type document_parent_type NOT NULL GENERATED ALWAYS AS ('invoice'::document_parent_type) STORED,
    tax_rate_id         bigint NOT NULL REFERENCES tax_rates (id),
    taxable_amount      numeric(12, 2) NOT NULL DEFAULT 0,
    tax_amount          numeric(12, 2) NOT NULL DEFAULT 0,
    surcharge_amount    numeric(12, 2) NOT NULL DEFAULT 0,
    PRIMARY KEY (invoice_id, tax_rate_id),
    CONSTRAINT invoice_tax_lines_invoice_id_fkey FOREIGN KEY (invoice_id, invoice_parent_type)
        REFERENCES billing_documents (id, parent_type) ON DELETE CASCADE,
    CONSTRAINT invoice_tax_lines_amounts_chk CHECK (taxable_amount >= 0 AND tax_amount >= 0 AND surcharge_amount >= 0)
);
CREATE INDEX invoice_tax_lines_tax_rate_id_idx ON invoice_tax_lines (tax_rate_id);

CREATE TABLE invoice_tag_links (
    invoice_id          bigint NOT NULL,
    invoice_parent_type document_parent_type NOT NULL GENERATED ALWAYS AS ('invoice'::document_parent_type) STORED,
    tag_id              bigint NOT NULL REFERENCES invoice_tags (id),
    PRIMARY KEY (invoice_id, tag_id),
    CONSTRAINT invoice_tag_links_invoice_id_fkey FOREIGN KEY (invoice_id, invoice_parent_type)
        REFERENCES billing_documents (id, parent_type) ON DELETE CASCADE
);
CREATE INDEX invoice_tag_links_tag_id_idx ON invoice_tag_links (tag_id);

CREATE TABLE job_tag_links (
    job_id bigint NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
    tag_id bigint NOT NULL REFERENCES job_tags (id),
    PRIMARY KEY (job_id, tag_id)
);
CREATE INDEX job_tag_links_tag_id_idx ON job_tag_links (tag_id);
