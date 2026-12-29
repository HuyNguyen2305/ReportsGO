-- Optional layer over reports_live.sql: takes job, invoice and recurring-invoice status from RecurringJob_Go, where
-- staff complete, cancel and void them. Run it after reports_live.sql, in a database that also holds the RecurringJob
-- tenant schema `rj`. A row that never reached RecurringJob (no portal.recurringjob_links row) keeps the portal's
-- own status. Safe to run again. See docs/portal-link.md.
--
-- shortcut: the schema is the literal `rj` and a visit's day is read in America/Chicago (the portal's default
-- BUSINESS_TZ); edit both literals for another tenant schema or zone.

-- Visits staff moved: booked_on is the day the portal knows, visit_on the day it is on now, and days every day it was
-- moved to. A move is always to a later day, so the last one is the current one.
CREATE OR REPLACE VIEW reports_live.moved_visits AS
WITH RECURSIVE moves AS (
    SELECT o.job_id, o.occurrence_date AS booked_on, o.rescheduled_to AS visit_on
    FROM rj.job_occurrences o WHERE o.status = 'rescheduled'
    UNION ALL
    SELECT m.job_id, m.booked_on, o.rescheduled_to
    FROM moves m
    JOIN rj.job_occurrences o ON o.job_id = m.job_id AND o.occurrence_date = m.visit_on AND o.status = 'rescheduled'
)
SELECT job_id, booked_on, max(visit_on) AS visit_on, array_agg(visit_on) AS days
FROM moves GROUP BY job_id, booked_on;

-- RecurringJob's occurrence status wins over the portal's; a visit it has no occurrence for yet keeps the portal's.
-- A moved visit is reported once, on its new day at the booked time of day.
CREATE OR REPLACE VIEW reports_live.jobs AS
SELECT w.id, w.customer_id, b.location_id, w.service_id AS service_type_id,
       (CASE WHEN o.status = 'completed' THEN 'completed'
             WHEN o.status IN ('canceled', 'terminate_service') THEN 'cancelled'
             WHEN o.status = 'confirmed' THEN 'confirmed'
             WHEN b.cancelled_at IS NOT NULL THEN 'cancelled'
             WHEN w.status = 'completed' THEN 'completed'
             WHEN w.status = 'in_progress' THEN 'confirmed'
             ELSE 'unconfirmed' END)::public.job_status AS status,
       (CASE WHEN m.visit_on IS NULL THEN b.starts_at
             ELSE (m.visit_on + (b.starts_at AT TIME ZONE 'America/Chicago')::time) AT TIME ZONE 'America/Chicago' END) AS scheduled_at, ((e.total_cents - e.tax_cents) / 100.0)::numeric(12, 2) AS invoice_value, w.created_at,
       NULL::timestamptz AS deleted_at, COALESCE(o.completed_at, w.completed_at) AS completed_at,
       (b.source = 'online') AS booked_online
FROM portal.work_orders w
JOIN portal.bookings b ON b.id = w.booking_id
JOIN portal.billing_documents e ON e.id = b.estimate_id
LEFT JOIN portal.recurringjob_links l
       ON l.kind = CASE WHEN b.series_id IS NULL THEN 'booking' ELSE 'series' END AND l.local_id = COALESCE(b.series_id, b.id)
LEFT JOIN reports_live.moved_visits m
       ON m.job_id = l.remote_id AND m.booked_on = (b.starts_at AT TIME ZONE 'America/Chicago')::date
LEFT JOIN rj.job_occurrences o
       ON o.job_id = l.remote_id AND o.occurrence_date = COALESCE(m.visit_on, (b.starts_at AT TIME ZONE 'America/Chicago')::date);

-- An invoice RecurringJob has paid, voided or refunded shows so (ReportsGO has no refunded status: it is void).
-- After a refund the portal knows better: an invoice paid again, or partly refunded, shows the portal's status.
-- An occurrence can hold several invoices (a voided one frees it for a new one), so the live one is read.
-- Unpaid invoices follow a moved visit and paid ones stay behind, so every day the visit was on is searched.
CREATE OR REPLACE VIEW reports_live.billing_documents AS
SELECT d.id, d.number::text AS document_number, d.customer_id, w.id AS job_id, c.email AS billing_email,
       d.document_date, (d.total_cents / 100.0)::numeric(12, 2) AS total,
       (CASE WHEN rd.status = 'refunded' AND d.status = 'paid' THEN 'paid'
             WHEN d.status = 'partially_paid' AND (rd.status = 'refunded' OR (rd.status = 'paid' AND EXISTS (
                  SELECT 1 FROM portal.payments p WHERE p.billing_document_id = d.id AND p.status = 'refunded'))) THEN 'partial_paid'
             WHEN rd.status IN ('void', 'refunded') THEN 'void'
             WHEN rd.status = 'paid' THEN 'paid'
             WHEN d.status = 'open' THEN 'sent'
             WHEN d.status = 'partially_paid' THEN 'partial_paid' ELSE d.status END)::public.billing_status AS status,
       d.created_at, NULL::timestamptz AS deleted_at, d.parent_type::public.document_parent_type AS parent_type,
       (d.tax_cents / 100.0)::numeric(12, 2) AS tax
FROM portal.billing_documents d
JOIN portal.customers c ON c.id = d.customer_id
LEFT JOIN portal.bookings b ON d.parent_type = 'invoice' AND b.estimate_id = d.converted_from_id
LEFT JOIN portal.work_orders w ON w.booking_id = b.id
LEFT JOIN portal.recurringjob_links l
       ON l.kind = CASE WHEN b.series_id IS NULL THEN 'booking' ELSE 'series' END AND l.local_id = COALESCE(b.series_id, b.id)
LEFT JOIN reports_live.moved_visits m
       ON m.job_id = l.remote_id AND m.booked_on = (b.starts_at AT TIME ZONE 'America/Chicago')::date
LEFT JOIN LATERAL (
    SELECT cd.status FROM rj.customer_documents cd
    WHERE cd.type = 'invoice' AND cd.job_id = l.remote_id
      AND (cd.occurrence_date = (b.starts_at AT TIME ZONE 'America/Chicago')::date OR cd.occurrence_date = ANY (m.days))
    ORDER BY (cd.status IN ('void', 'refunded')), cd.created_at DESC LIMIT 1
) rd ON true;

-- The repeat rule is RecurringJob's job recurrence (staff can edit it there); the weekday stays the portal's.
-- Its count already leaves out the visits before a split; the portal's does not.
CREATE OR REPLACE VIEW reports_live.recurring_invoices AS
SELECT s.id, s.customer_id,
       (CASE COALESCE(j.recurrence ->> 'frequency', v.repeat_unit)
             WHEN 'daily' THEN 'day' WHEN 'weekly' THEN 'week' WHEN 'monthly' THEN 'month'
             ELSE 'year' END)::public.frequency_unit AS frequency_unit,
       COALESCE((j.recurrence ->> 'interval')::int, v.repeat_every) AS frequency_interval,
       (CASE WHEN v.repeat_unit = 'weekly' THEN extract(dow FROM s.first_starts_at AT TIME ZONE 'UTC') END)::smallint AS weekday,
       (CASE WHEN j.recurrence IS NULL THEN v.ends_after - LEAST(s.prior_visits, v.ends_after) ELSE (j.recurrence ->> 'endsAfterCount')::int END) AS occurrences,
       'create_only'::public.recurring_action AS action,
       (CASE WHEN s.ended_at IS NOT NULL
                  OR (j.recurrence ->> 'endsOnDate')::date < (now() AT TIME ZONE 'America/Chicago')::date THEN 'ended'
             ELSE 'active' END)::public.recurring_status AS status,
       (COALESCE(NULLIF((SELECT sum(i.quantity * i.unit_price_cents) FROM portal.service_items i
                         WHERE i.service_id = s.service_id), 0), v.price_cents)::numeric / 100.0)::numeric(12, 2) AS total_value,
       (s.first_starts_at AT TIME ZONE 'UTC')::date AS started_on,
       (CASE WHEN j.recurrence IS NULL THEN v.ends_on ELSE (j.recurrence ->> 'endsOnDate')::date END) AS ends_on,
       NULL::bigint AS next_invoice_id, NULL::date AS next_invoice_date, s.created_at,
       s.generated_through
FROM portal.booking_series s
JOIN portal.services v ON v.id = s.service_id
LEFT JOIN portal.recurringjob_links l ON l.kind = 'series' AND l.local_id = s.id
LEFT JOIN rj.jobs j ON j.id = l.remote_id;
