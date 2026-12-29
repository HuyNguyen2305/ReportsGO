# Reading ClientPortalGO data

ReportsGO can report on the invoices, estimates, payments and visits of ClientPortalGO (the sibling project) with no
change to either service's code. The two live in **one Postgres database**, in separate schemas, and a set of views
shows the portal's tables in ReportsGO's shape.

| Schema | Holds | Used by |
|---|---|---|
| `portal` | ClientPortalGO's tables | portal `DATABASE_URL=...?search_path=portal` (its migrations follow it) |
| `public` | ReportsGO's own tables | ReportsGO migrations |
| `reports_live` | the views in `db/portal/reports_live.sql` | ReportsGO `DATABASE_URL=...?search_path=reports_live,public` |

With that `search_path`, each report query finds the view of the same name first, so no report query changed. Every table
a report reads has a view, so a portal id never joins a same-numbered row in `public`.

## Setup
1. Put the portal in schema `portal`. A portal that already lives in `public` must move first
   (`ALTER TABLE ... SET SCHEMA portal` for each of its tables and sequences, then `schema_migrations`), because the
   two projects both have `customers`, `billing_documents` and `payments`.
2. Run ReportsGO's migrations against `public` (`task migrate:up` with a URL without the `search_path` above).
3. `task portal:views` creates or refreshes the views (needs `psql`; run it again after either schema changes).
4. Start ReportsGO with `search_path=reports_live,public`.

While `search_path` points at `reports_live`, ReportsGO's own `public` rows for the shadowed tables are hidden. This is
for a portal-backed deployment, not a mixed one.

## Mapping
| View | From | Notes |
|---|---|---|
| `customers`, `customer_phones`, `service_locations`, `service_types` | `customers`, `locations`, `services` | `name` is the display name; the portal's one phone is the only phone |
| `billing_documents` | `billing_documents` | cents become dollars; `tax` is the sales tax included in `total` (needs ClientPortalGO migration 000026 and ReportsGO migration 000030, so run both before refreshing the views); `number` is the document number; `open` shows as `sent` and `partially_paid` as `partial_paid`; an invoice's job is the work order of the estimate it came from |
| `payments` | `payments` | method and card brand/last 4 as the portal stored them (older payments are `other`); the status is the portal's (`paid`, `failed` or `refunded`; needs ClientPortalGO migration 000021, so migrate the portal before refreshing the views); the date is the payment's day in `America/Chicago` |
| `customers` also carries | `bookings` | `first_name`, `last_name`, `top_note` are empty (the portal keeps one name and no notes, so every name format shows the full name); `booked_online` is always true (every portal booking is made online); `status` is `lead` until the customer has a booking, then `active`; `lead_source_id` is empty |
| `lead_sources` | none | always empty: the portal records no lead source, so the Source filters of Online Bookings and Inbound Leads have no choices and every row's source is `none` |
| `jobs` | `work_orders` + `bookings` | one job per work order; `completed_at` is the work order's; cancelled booking = `cancelled`, `completed` = `completed`, `in_progress` = `confirmed`, `scheduled` = `unconfirmed`; value = the estimate total without sales tax; `booked_online` is the booking's `source` (`online` unless staff made it; needs ClientPortalGO migration 000022) |
| `recurring_invoices` | `booking_series` + `services` | the repeat rule is the service template's (`daily/weekly/monthly/yearly` become day/week/month/year, every `repeat_every`, weekday of the first job for weekly, `ends_after` less the visits placed before a split as the occurrence count); status `ended` once `ended_at` is set, else `active`; action `create_only`; total value = the template's lines, or its price when it has none; no next invoice; `generated_through` is the series' own (needs ClientPortalGO migration 000025 and ReportsGO migration 000031, so run both before refreshing the views) |
| `items`, `invoice_items` | `billing_document_items` | an item is a distinct line name (ids numbered by name on each read); an invoice line is `quantity x unit price`; estimate lines are left out |

## RecurringJob status (optional)
The portal mirrors its bookings, series and paid invoices into RecurringJob_Go, where staff complete, cancel and void them. To report that, put the RecurringJob tenant schema in the same database under the name `rj` and run `task portal:views:rj` after `task portal:views` (`db/portal/reports_live_rj.sql`). Without it the views above are unchanged.

| View | RecurringJob data used |
|---|---|
| `jobs` | the visit's occurrence: `completed` and `confirmed` as is, `canceled` and `terminate_service` as `cancelled`; a visit with no occurrence yet keeps the portal status; `completed_at` is the occurrence's, else the portal's |
| `billing_documents` | the visit's live invoice: `paid` shows paid, `void` and `refunded` show void (ReportsGO has no refunded status); after a refund, an invoice the customer paid again or still paid in part shows the portal's status |
| `recurring_invoices` | the series job's recurrence: unit, interval, occurrence count and end date; ended once its end date has passed |

Rows are matched through `portal.recurringjob_links` (`booking`, or `series` for a series' visits) and the visit's day in `America/Chicago`. A portal row with no link keeps the portal status. The schema name and the timezone are literals in the file. A visit staff moved to another day (`rescheduled`) is followed through `reports_live.moved_visits`: it is one job, on its new day at the booked time of day, with the new day's status, and its invoice is looked for on every day it was on.

`db/portal/missed_cancellations.sql` lists visits that customers cancelled, or that were due after their series ended, but that are still open on a day staff moved them to (an older portal missed both). It is read-only; staff cancel what it lists in RecurringJob.

## Limits
- Payments made before migration 000017 show as `other`.
- **Inbound Leads** lists customers who registered but have not booked; one who cancelled every booking is still active. **Online Bookings** lists every portal job, the cancelled ones included. Status is read live, not stored.
- **Void invoices** pass through as `void`; ReportsGO's own void rules apply unchanged.
- The payment timezone is a literal in `reports_live.sql`; change it if the portal's `BUSINESS_TZ` is not `America/Chicago`.
- `tests/integration/portal` builds both schemas from `../ClientPortalGO/migrations` and skips when that folder is absent.
