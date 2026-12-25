-- Reads ClientPortalGO data in ReportsGO's shape, for a deployment where the portal lives in schema `portal`
-- of the same database. Point ReportsGO's DATABASE_URL at search_path=reports_live,public and every report
-- query resolves to these views. Every table a report reads has a view here, so no portal id can join a row
-- of the same number in public. See docs/portal-link.md. Safe to run again.
--
-- shortcut: payment dates use America/Chicago, the portal's default BUSINESS_TZ; change the literal below if the
-- portal runs in another zone.

CREATE SCHEMA IF NOT EXISTS reports_live;

-- The portal keeps one name, no notes and no lead source, and every booking is made online. A customer who has not
-- booked yet is a lead; booking makes them active.
-- shortcut: lead is derived on every read (one NOT EXISTS per customer); store a status in the portal if that gets slow.
CREATE OR REPLACE VIEW reports_live.customers AS
SELECT c.id, c.account_number::text AS account_number, c.name AS display_name, c.email, c.created_at,
       ''::text AS first_name, ''::text AS last_name, ''::text AS top_note, NULL::bigint AS lead_source_id,
       true AS booked_online,
       (CASE WHEN EXISTS (SELECT 1 FROM portal.bookings b WHERE b.customer_id = c.id) THEN 'active' ELSE 'lead' END)
           ::public.customer_status AS status
FROM portal.customers c;

-- The portal records no lead source, so the Source filter has no choices.
CREATE OR REPLACE VIEW reports_live.lead_sources AS
SELECT NULL::bigint AS id, NULL::text AS name
WHERE false;

CREATE OR REPLACE VIEW reports_live.customer_phones AS
SELECT c.id, c.id AS customer_id, c.phone AS number
FROM portal.customers c
WHERE c.phone IS NOT NULL AND c.phone <> '';

CREATE OR REPLACE VIEW reports_live.service_locations AS
SELECT l.id, l.customer_id, l.street AS address_line1, ''::text AS address_line2, l.city, l.state, l.postal_code,
       l.created_at, ''::text AS county
FROM portal.locations l;

CREATE OR REPLACE VIEW reports_live.service_types AS
SELECT s.id, s.name
FROM portal.services s;

-- One job per work order. Cancelling the booking cancels the job. Its value is what the job earns, without sales tax.
CREATE OR REPLACE VIEW reports_live.jobs AS
SELECT w.id, w.customer_id, b.location_id, w.service_id AS service_type_id,
       (CASE WHEN b.cancelled_at IS NOT NULL THEN 'cancelled'
             WHEN w.status = 'completed' THEN 'completed'
             WHEN w.status = 'in_progress' THEN 'confirmed'
             ELSE 'unconfirmed' END)::public.job_status AS status,
       b.starts_at AS scheduled_at, ((e.total_cents - e.tax_cents) / 100.0)::numeric(12, 2) AS invoice_value, w.created_at,
       NULL::timestamptz AS deleted_at, w.completed_at, (b.source = 'online') AS booked_online
FROM portal.work_orders w
JOIN portal.bookings b ON b.id = w.booking_id
JOIN portal.billing_documents e ON e.id = b.estimate_id;

-- Invoices and estimates. An invoice's job is the work order of the estimate it was converted from.
CREATE OR REPLACE VIEW reports_live.billing_documents AS
SELECT d.id, d.number::text AS document_number, d.customer_id, w.id AS job_id, c.email AS billing_email,
       d.document_date, (d.total_cents / 100.0)::numeric(12, 2) AS total,
       (CASE d.status WHEN 'open' THEN 'sent' WHEN 'partially_paid' THEN 'partial_paid' ELSE d.status END)::public.billing_status AS status,
       d.created_at, NULL::timestamptz AS deleted_at, d.parent_type::public.document_parent_type AS parent_type,
       (d.tax_cents / 100.0)::numeric(12, 2) AS tax
FROM portal.billing_documents d
JOIN portal.customers c ON c.id = d.customer_id
LEFT JOIN portal.bookings b ON d.parent_type = 'invoice' AND b.estimate_id = d.converted_from_id
LEFT JOIN portal.work_orders w ON w.booking_id = b.id;

-- The method and card summary come from the portal's payments (000017); older payments are "other".
CREATE OR REPLACE VIEW reports_live.payments AS
SELECT p.id, d.customer_id, p.billing_document_id AS invoice_id,
       p.method::public.payment_method_type AS method_type, p.card_brand, p.card_last4::char(4) AS card_last4,
       (p.amount_cents / 100.0)::numeric(12, 2) AS amount,
       (p.paid_at AT TIME ZONE 'America/Chicago')::date AS payment_date, p.status::public.payment_status AS status,
       p.created_at, NULL::timestamptz AS deleted_at, 'invoice'::public.document_parent_type AS invoice_parent_type
FROM portal.payments p
JOIN portal.billing_documents d ON d.id = p.billing_document_id;

-- A booking series is a recurring invoice; its repeat rule lives on the service template. The portal sends no
-- emails and keeps no next invoice, so action is create_only and the next invoice is empty. The visits placed before
-- a new repeat rule split the series count toward "ends after N", so they come off the occurrences.
-- shortcut: weekday and start date are read in UTC like the portal's own series, and the next invoice date is
-- empty; compute it from generated_through if a report needs it.
CREATE OR REPLACE VIEW reports_live.recurring_invoices AS
SELECT s.id, s.customer_id,
       (CASE v.repeat_unit WHEN 'daily' THEN 'day' WHEN 'weekly' THEN 'week' WHEN 'monthly' THEN 'month'
                           ELSE 'year' END)::public.frequency_unit AS frequency_unit,
       v.repeat_every AS frequency_interval,
       (CASE WHEN v.repeat_unit = 'weekly' THEN extract(dow FROM s.first_starts_at AT TIME ZONE 'UTC') END)::smallint AS weekday,
       v.ends_after - LEAST(s.prior_visits, v.ends_after) AS occurrences, 'create_only'::public.recurring_action AS action,
       (CASE WHEN s.ended_at IS NULL THEN 'active' ELSE 'ended' END)::public.recurring_status AS status,
       -- the template's lines; a template saved with only a price has no lines, so its price stands in
       (COALESCE(NULLIF((SELECT sum(i.quantity * i.unit_price_cents) FROM portal.service_items i
                         WHERE i.service_id = s.service_id), 0), v.price_cents)::numeric / 100.0)::numeric(12, 2) AS total_value,
       (s.first_starts_at AT TIME ZONE 'UTC')::date AS started_on, v.ends_on,
       NULL::bigint AS next_invoice_id, NULL::date AS next_invoice_date, s.created_at,
       s.generated_through
FROM portal.booking_series s
JOIN portal.services v ON v.id = s.service_id;

-- The portal has no item catalog, so an item is a distinct line name.
-- shortcut: item ids are numbered by name on every read; add a catalog table to the portal if this gets slow.
CREATE OR REPLACE VIEW reports_live.items AS
SELECT (row_number() OVER (ORDER BY n.name))::bigint AS id, n.name
FROM (SELECT DISTINCT i.name FROM portal.billing_document_items i) n;

CREATE OR REPLACE VIEW reports_live.invoice_items AS
SELECT i.id, i.billing_document_id AS invoice_id, 'invoice'::public.document_parent_type AS invoice_parent_type,
       it.id AS item_id, (i.quantity * i.unit_price_cents / 100.0)::numeric(12, 2) AS line_total
FROM portal.billing_document_items i
JOIN portal.billing_documents d ON d.id = i.billing_document_id AND d.parent_type = 'invoice'
JOIN reports_live.items it ON it.name = i.name;
