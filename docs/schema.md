# Database schema

PostgreSQL 18, managed by `golang-migrate` (`migrations/`). Single company, header-level data only.
Statuses are Postgres ENUMs; money is `numeric(12,2)`; the Active / Deleted tabs map to `deleted_at`.

## Relationships

```
service_types ─┬─< jobs >─ service_locations
               │      ▲
               │   customers ─┬─< customer_phones
               │              ├─< service_locations
               │              ├─< billing_documents >─< invoice_items >─ items
               │              │     (parent_type = invoice | estimate)
               │              ├─< recurring_invoices (next_invoice_id ─> invoices)
               │              └─< payments ─> invoice_id
```

`billing_documents` holds both invoices and estimates (migration 000009 merged the former `invoices` and `estimates` tables), told apart by `parent_type`:

- `UNIQUE (parent_type, document_number)`: an invoice and an estimate may share a number.
- Statuses depend on the type (`billing_documents_status_chk`): invoices `draft/sent/paid/void`, estimates `draft/sent/accepted/declined`.
- Estimates have no job (`billing_documents_estimate_chk`).
- `payments.invoice_id`, `recurring_invoices.next_invoice_id` and `invoice_items.invoice_id` can only reference invoices; a generated `*_parent_type` column plus a composite foreign key enforce it.

**Estimate ids change in migration 000009.** The migration re-inserts the former `estimates` rows into `billing_documents`, so each estimate gets a new id from the shared sequence (rolling back gives them new ids again). Numbers, dates, statuses, totals and delete flags are preserved; ids are not, because invoice ids and estimate ids overlapped and cannot be kept.

## Migrations since 000013

| Migration | Change |
|---|---|
| 000013 - 000021 | Added tax, items, card, credit, job-field, material, email, booking and device tables and columns for reports that no longer exist or no longer read them (see 000023 and 000024) |
| 000022 | Dropped `customers.billing_email`, `customer_phones.kind`, `billing_documents.recurring_invoice_id`, `items.unit_price` / `active`, `invoice_items.description` / `quantity` / `unit_price` / `taxable` (`invoice_items` keeps the item and the line total) |
| 000023 | Dropped the Material Use, Device Tracking, System Email History and Documents tables |
| 000025 | Brought back `customers.first_name` / `last_name` / `top_note` / `lead_source_id` / `booked_online` / `status`, the `customer_status` type and `lead_sources`, for the Online Bookings and Inbound Leads reports (the portal link fills them; see `docs/portal-link.md`). The down migration drops them again |
| 000024 | Dropped what the portal never fills: tables `users`, `lead_sources`, `payment_terms`, `invoice_tags`, `invoice_tag_links`, `job_tags`, `job_tag_links`, `tax_rates`, `invoice_tax_lines`, `credits`, `credit_applications`, `customer_payment_methods`; columns `customers.first_name` / `last_name` / `top_note` / `lead_source_id` / `booked_online` / `status`, `jobs.assigned_to` / `in_work_pool` / `tax_amount` / `lead_source_id`, `payments.credit_id` / `received_by`, `billing_documents.discount` / `payment_terms_id` / `signature_status` / `frequency_label` / `created_by` / `archived_at`. Credit payments are deleted, archived documents become deleted, and `payments.invoice_id` is now `NOT NULL`. The down migration restores the structure, not the rows |
| 000030 | Added `billing_documents.tax`, the sales tax included in `total` (0 when there is none; the portal's views fill it) |
| 000031 | Added `recurring_invoices.generated_through`, the last day whose visits already exist as jobs (empty when not known; the portal's views fill it) |

Take a database backup before running 000023 and 000024.

**Derived, not stored**

- **Balance** of an invoice = `total - SUM(payments.amount)` of its paid, not deleted payments.
- **Service state** of a payment: the state of the service location of the invoice's job.
- Service Lookup tabs: *Active* = `deleted_at IS NULL`; *Deleted* = `deleted_at IS NOT NULL`.
- Sales Forecast and Revenue are one report (`type=forecast|revenue`, see `docs/api/sales-breakdown.md`). The forecast
  adds up scheduled jobs (`invoice_value`, by scheduled month) and invoices without a job (by invoice month); revenue adds
  up paid invoice payments (by payment month). Recurring invoices are not projected. Neither needs a table of its own.

## Report column → table.column

| Report | Column | Source |
|---|---|---|
| Invoices | Account # | `customers.account_number` |
| | Invoice # | `billing_documents.document_number` (`parent_type = 'invoice'`) |
| | Customer | `customers.display_name` |
| | Job | `jobs` → `service_types.name` + `service_locations` |
| | Billing Email | `billing_documents.billing_email` |
| | Date / Total / Status | `billing_documents.document_date` / `total` / `status` |
| Estimates | Estimate / Account # / Customer | `billing_documents.document_number` (`parent_type = 'estimate'`) / `customers.account_number` / `customers.display_name` |
| | Phone | `customer_phones` |
| | Billing Email / Date / Total / Status | `billing_documents.*` |
| Payments | Payment For | `payments.invoice_id` → `billing_documents.document_number` |
| | Method | `payments.method_type`, `card_brand`, `card_last4` |
| | Date / Amount / Status | `payments.payment_date` / `amount` / `status` |
| Recurring Invoices | Repeats | `frequency_unit`, `frequency_interval`, `weekday`, `occurrences` |
| | Action / Status / Total Value | `action` / `status` / `total_value` |
| | Started / End Date / Next Invoice | `started_on` / `ends_on` / `next_invoice_id`, `next_invoice_date` |
| New Jobs | Service Type / Invoice Value | `service_types.name` / `jobs.invoice_value` |
| | Job Created Date / Status | `jobs.created_at` / `jobs.status` |
| | Phone / Service Address | first `customer_phones.number` (lowest id) / `jobs.location_id` → `service_locations` |
| New Customers | Date / Email | `customers.created_at` / `email` |
| | Service Address | `service_locations` |
| | Job Created Date / Completed Jobs | derived from `jobs` |
| Service Lookup | Customer / Phone | `customers.display_name` / `customer_phones` |
| | Service Type / Scheduled Date | `service_types.name` / `jobs.scheduled_at` |
| | Address / City / Zip / County | `service_locations.address_line1`, `city`, `postal_code`, `county` |
| | Invoice Value / Job Status | `jobs.invoice_value` / `jobs.status` |
| | Active / Deleted tabs | `jobs.deleted_at` |
| Customers w/o Active Jobs | Account # / Customer | `customers.account_number` / `display_name` |
| | Last Service Type / Job Status / Last Service Date | latest `jobs` row: `service_types.name` / `status` / `scheduled_at` |
| Locations w/o Active Jobs | Account # / Customer / Phone | as above, per `service_locations` row |
| | Service Address / City / Zip | `service_locations.*` |
| | Last Service Type / Job Status / Last Service Date | latest `jobs` row of that location |
| Accounts Aging | Customer - Location | `customers.display_name` + the invoice job's `service_locations` |
| | Billing Email / Phone | `billing_documents.billing_email` / `customer_phones` |
| | Current / 1-30 / 31-60 / 61-90 / 90+ Days, Total | unpaid balance of invoices (`total` - `payments`) by days past the due date (`document_date` + `INVOICE_TERMS_DAYS`) |
| Payments Collected | Payment For / Customer / Method / Date / Amount | `payments.*`, `customers.display_name` |
| | Service State | `service_locations.state` of the invoice's job |
| Total Sales | Invoice / Customer / Date / Status / Amount | `billing_documents.*` (`parent_type = 'invoice'`), `customers.display_name` |
| Sales Forecast, Revenue | By Client / Service | `customers`, `service_types` |
| | By Item | `invoice_items` → `items.name` |

## Assumptions to confirm
- Enum values not visible in the screenshots (e.g. estimate statuses `accepted`/`declined`, `recurring_status.paused`).
- New Customers: a customer can have several service locations and several jobs, so Service Address is the first location (lowest id), Job Created Date is the first job (earliest created, not deleted, any status) and Completed Jobs counts the completed jobs that are not deleted. Confirm these rules against the real screen.
- "Locations w/o Active Jobs" is the screen the request called "Address w/o Active Jobs".
- The seed figures for items are plausible October 2026 data, not the exact screenshot numbers.
