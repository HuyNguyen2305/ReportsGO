-- The portal fills none of these, so no report reads them any more. Dropping a column also drops the indexes and
-- check constraints that name it, so the estimate rule is rebuilt without its dropped columns.

-- Credits are gone: a payment now always belongs to an invoice. Archived documents stay out of the reports as deleted.
DELETE FROM payments WHERE invoice_id IS NULL;
UPDATE billing_documents SET deleted_at = archived_at WHERE archived_at IS NOT NULL AND deleted_at IS NULL;

DROP TABLE credit_applications;
DROP TABLE customer_payment_methods;
DROP TABLE invoice_tax_lines;
DROP TABLE invoice_tag_links;
DROP TABLE job_tag_links;

ALTER TABLE payments DROP COLUMN credit_id, DROP COLUMN received_by;
ALTER TABLE payments ALTER COLUMN invoice_id SET NOT NULL;
DROP TABLE credits;

ALTER TABLE billing_documents DROP CONSTRAINT billing_documents_estimate_chk;
ALTER TABLE billing_documents
    DROP COLUMN discount,
    DROP COLUMN payment_terms_id,
    DROP COLUMN signature_status,
    DROP COLUMN frequency_label,
    DROP COLUMN created_by,
    DROP COLUMN archived_at;
ALTER TABLE billing_documents
    ADD CONSTRAINT billing_documents_estimate_chk CHECK (parent_type = 'invoice' OR job_id IS NULL);

ALTER TABLE jobs
    DROP COLUMN assigned_to,
    DROP COLUMN in_work_pool,
    DROP COLUMN tax_amount,
    DROP COLUMN lead_source_id;
ALTER TABLE customers
    DROP COLUMN first_name,
    DROP COLUMN last_name,
    DROP COLUMN top_note,
    DROP COLUMN lead_source_id,
    DROP COLUMN booked_online,
    DROP COLUMN status;

DROP TABLE job_tags;
DROP TABLE invoice_tags;
DROP TABLE tax_rates;
DROP TABLE payment_terms;
DROP TABLE lead_sources;
DROP TYPE customer_status;
DROP TYPE signature_status;
DROP TABLE users;

-- The partial indexes that named a dropped column went with it; these are their replacements.
CREATE INDEX billing_documents_active_type_date_idx ON billing_documents (parent_type, document_date, id)
    WHERE deleted_at IS NULL;
CREATE INDEX jobs_active_scheduled_idx ON jobs (scheduled_at, id) WHERE deleted_at IS NULL;
