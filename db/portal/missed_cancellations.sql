-- Lists visits the customer cancelled that are still open in RecurringJob, because staff had moved them to another day
-- and the portal used to cancel only the original one. It changes nothing. Run it after `task portal:views:rj`:
--   psql "$DATABASE_URL" -f db/portal/missed_cancellations.sql
-- Staff cancel each visit in RecurringJob, on visit_on. The literals `rj` and America/Chicago are as in
-- reports_live_rj.sql.
WITH cancelled AS (
    -- a cancelled booking, single or of a series
    SELECT CASE WHEN b.series_id IS NULL THEN 'booking' ELSE 'series' END AS kind, COALESCE(b.series_id, b.id) AS local_id,
           b.starts_at, b.customer_id, b.location_id, b.service_id, b.cancelled_at
    FROM portal.bookings b
    WHERE b.cancelled_at IS NOT NULL
    UNION ALL
    -- a series ended before its first visit, which therefore never became a booking
    SELECT 'series', s.id, s.first_starts_at, s.customer_id, s.location_id, s.service_id, s.ended_at
    FROM portal.booking_series s
    WHERE (s.ended_at AT TIME ZONE 'America/Chicago')::date < (s.first_starts_at AT TIME ZONE 'America/Chicago')::date
      AND NOT EXISTS (SELECT 1 FROM portal.bookings b WHERE b.series_id = s.id)
)
SELECT m.visit_on, to_char(x.starts_at AT TIME ZONE 'America/Chicago', 'HH24:MI') AS visit_time,
       c.name AS customer, c.phone, concat_ws(', ', a.street, a.city, a.state, a.postal_code) AS address, v.name AS service,
       o.status, m.booked_on, x.cancelled_at, m.job_id AS recurringjob_job_id
FROM cancelled x
JOIN portal.recurringjob_links l ON l.kind = x.kind AND l.local_id = x.local_id
JOIN reports_live.moved_visits m
     ON m.job_id = l.remote_id AND m.booked_on = (x.starts_at AT TIME ZONE 'America/Chicago')::date
JOIN rj.job_occurrences o
     ON o.job_id = m.job_id AND o.occurrence_date = m.visit_on AND o.status IN ('unconfirmed', 'confirmed')
JOIN portal.customers c ON c.id = x.customer_id
JOIN portal.locations a ON a.id = x.location_id
JOIN portal.services v ON v.id = x.service_id
ORDER BY m.visit_on, visit_time, c.name;
