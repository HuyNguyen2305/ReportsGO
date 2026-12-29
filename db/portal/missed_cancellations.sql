-- Lists visits that were called off but are still open in RecurringJob, because staff had moved them to another day: ones
-- the customer cancelled, and ones a series was due after it ended. An older portal missed both. It changes nothing. Run it after `task portal:views:rj`:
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
    -- a visit due after its series ended, which never became a booking; a series ends no earlier than its last live booking
    SELECT 'series', s.id, d.starts_at, s.customer_id, s.location_id, s.service_id, s.ended_at
    FROM portal.booking_series s
    JOIN portal.recurringjob_links l ON l.kind = 'series' AND l.local_id = s.id
    -- the day the rule gave the visit, not one it was moved to on the way
    JOIN rj.job_occurrences o ON o.job_id = l.remote_id AND o.status = 'rescheduled' AND o.rescheduled_from IS NULL
    CROSS JOIN LATERAL (SELECT (o.occurrence_date + (s.first_starts_at AT TIME ZONE 'America/Chicago')::time)
                               AT TIME ZONE 'America/Chicago' AS starts_at) d
    WHERE o.occurrence_date > (GREATEST(s.ended_at, (SELECT max(b.starts_at) FROM portal.bookings b
                                                     WHERE b.series_id = s.id AND b.cancelled_at IS NULL)) AT TIME ZONE 'America/Chicago')::date
      AND s.ended_at IS NOT NULL
      AND NOT EXISTS (SELECT 1 FROM portal.bookings b WHERE b.series_id = s.id AND b.starts_at = d.starts_at) -- listed above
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
