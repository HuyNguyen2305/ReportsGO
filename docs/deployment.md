# Deployment checklist: December 2026 release

Upgrades RecurringJob_Go, ClientPortalGO, ReportsGO and DashboardGO to `main`. The order matters. It is written for an
upgrade where the first three share one Postgres database, in the schemas `rj`, `portal` and `public` + `reports_live`.
For a first install, do the setup in [portal-link.md](portal-link.md) first.

Commands are for bash (Git Bash on Windows) and run from the folder that holds the four repositories. The first
migration command on a machine can take a few minutes, because it builds the migration tool.

## Settle first
- [ ] The three services share one database, and the RecurringJob schema is called `rj`. If it has another name, change
      the literal `rj` in `db/portal/reports_live_rj.sql` and `db/portal/missed_cancellations.sql`, and below.
- [ ] Everyone who calls RecurringJob_Go is known (staff screens, scripts). After step 2 a call without a key gets 401.
- [ ] Everyone who calls ReportsGO and DashboardGO is known too. From this release both need a key (steps 4 and 5). Only
      servers may hold one: a key inside a web page can be read by anyone.
- [ ] Calls between the services go over HTTPS or a private network, because keys travel with every request.
- [ ] The portal's email works: `MAIL_API_KEY`, `MAIL_FROM` and `APP_ENV=production` are set. Without the key an email is
      only written to the log and then dropped.
- [ ] No test copy of the portal will run on live data with a mail key: it would email real customers.
- [ ] All time zones agree. The defaults do not:

| Where | Setting | Default |
|---|---|---|
| ClientPortalGO | `BUSINESS_TZ` | `America/Chicago` |
| View files in `db/portal` | literal | `America/Chicago` |
| ReportsGO | `APP_TIMEZONE` | `UTC` |
| DashboardGO | `BUSINESS_TZ` | `Asia/Ho_Chi_Minh` |
| RecurringJob_Go | `timezone` in `/settings` | `UTC` |

RecurringJob_Go refuses to change its zone once the business has a job, so if that one is wrong, decide what to do
before going on.

## 1. Prepare
Three addresses for the shared database. `psql` and `pg_dump` reject an address with `search_path` in it, so the view
and backup commands need the plain one.

```bash
export DB='postgres://USER:PASSWORD@HOST:5432/NAME?sslmode=disable'   # plain: ReportsGO migrations, psql, pg_dump
export DB_PORTAL="$DB&search_path=portal"                             # portal migrations and app
export DB_LIVE="$DB&search_path=reports_live,public"                  # ReportsGO app
export DASH_DB='postgres://USER:PASSWORD@HOST:5432/DASHBOARD?sslmode=disable'
```

- [ ] Check out `main` and pull in all four repositories.
- [ ] Keep the programs that run now, for a rollback.
- [ ] Back up both databases, and check the files are not empty:

```bash
pg_dump -Fc -f shared-before.dump "$DB"
pg_dump -Fc -f dashboard-before.dump "$DASH_DB"
```

- [ ] Write down the versions. `dirty` must be `f`.

```bash
psql "$DB" -c 'SELECT version, dirty FROM portal.schema_migrations' \
           -c 'SELECT version, dirty FROM public.schema_migrations' \
           -c 'SELECT max(filename) FROM rj.schema_migrations'
```

## 2. RecurringJob_Go
- [ ] Migrate. Always name the schema: the default is `public`, which is ReportsGO's. Uses `DB_HOST`, `DB_PORT`,
      `DB_USER`, `DB_PASSWORD` and `DB_NAME`.

```bash
(cd RecurringJob_Go && go run ./cmd/migrate -schema rj)   # applies 0009_one_visit_at_a_time.sql
```

- [ ] Make one key for the portal and one for each other caller. A key is shown only once.

```bash
(cd RecurringJob_Go && go run ./cmd/apikey -name portal -schema rj -access visits)
(cd RecurringJob_Go && go run ./cmd/apikey -name staff -schema rj)
```

- [ ] Put the printed entries in `API_KEYS`, separated by commas. The service does not start without it.
- [ ] Give each caller its key (`Authorization: Bearer <key>`), then start the new version.
- [ ] Check: the health check gives 200, a call without a key 401, and one with the portal's key 200.

```bash
RJ=http://localhost:8080   # RecurringJob_Go's address
curl -s -o /dev/null -w '%{http_code}\n' "$RJ/healthz"
curl -s -o /dev/null -w '%{http_code}\n' "$RJ/visits?from=2027-01-01&to=2027-01-08"
curl -s -o /dev/null -w '%{http_code}\n' -H "Authorization: Bearer $PORTAL_KEY" "$RJ/visits?from=2027-01-01&to=2027-01-08"
```

## 3. ClientPortalGO: database only
- [ ] Migrate to version 29. The old portal keeps running; the new one starts in step 6.

```bash
(cd ClientPortalGO && DATABASE_URL="$DB_PORTAL" go tool -modfile=tools/go.mod task migrate:up)
```

## 4. ReportsGO
- [ ] Migrate to version 31, then refresh the views, both files one right after the other. Between the two, reports
      show the portal's status instead of RecurringJob's.

```bash
cd ReportsGO
DATABASE_URL="$DB" go tool -modfile=tools/go.mod task migrate:up
DATABASE_URL="$DB" go tool -modfile=tools/go.mod task portal:views && \
DATABASE_URL="$DB" go tool -modfile=tools/go.mod task portal:views:rj
cd ..
```

- [ ] Make a key for DashboardGO, and one for each other caller of ReportsGO. Keep the key for the caller; the `entry` goes in
      ReportsGO's `API_KEYS`, separated by commas. The service does not start without it.

```bash
KEY=$(openssl rand -hex 32); echo "key: $KEY"; echo "entry: dashboard:$(printf %s "$KEY" | sha256sum | cut -d' ' -f1)"
```

- [ ] Have step 5 ready to go: from the moment the new ReportsGO starts, the old DashboardGO gets 401 from it.
- [ ] Set `DATABASE_URL` to `$DB_LIVE`, `APP_TIMEZONE`, and `INVOICE_TERMS_DAYS` (days until an invoice is due; 0 = at once).
- [ ] Start the new version, only after the views: on the old ones Recurring Invoices fails.
- [ ] Check that each report gives 200 with the key, and 401 without it. `/readyz` is not enough, it only reaches the
      database.

```bash
REPORTS=http://localhost:8080   # ReportsGO's address
curl -s -o /dev/null -w 'no key %{http_code}\n' "$REPORTS/api/v1/reports/invoices"
for r in invoices estimates payments new-jobs recurring-invoices accounts-aging; do
  curl -s -o /dev/null -w "$r %{http_code}\n" -H "Authorization: Bearer $REPORTS_KEY" "$REPORTS/api/v1/reports/$r"
done
```

## 5. DashboardGO
- [ ] Deploy right after step 4; until then its ReportsGO widgets fail. There is nothing to migrate.
- [ ] Set `REPORTS_API_KEY` to DashboardGO's key from step 4, next to `REPORTS_API_URL`, and check `BUSINESS_TZ`.
- [ ] Make a key for each caller of DashboardGO with the command in step 4 (use the caller's name instead of
      `dashboard`), and put the entries in DashboardGO's own `API_KEYS`. The service does not start without it.
- [ ] Start it, and check that each widget gives 200 with a caller's key, and 401 without one:

```bash
DASHBOARD=http://localhost:8080   # DashboardGO's address
curl -s -o /dev/null -w 'no key %{http_code}\n' "$DASHBOARD/api/v1/dashboard/stats"
for w in stats jobs invoices invoices/aging estimates payments sales-forecast revenue-per-month; do
  curl -s -o /dev/null -w "$w %{http_code}\n" -H "Authorization: Bearer $DASHBOARD_KEY" "$DASHBOARD/api/v1/dashboard/$w"
done
```

## 6. ClientPortalGO: the app
Within about a minute of starting, the new portal emails every customer whose upcoming visit staff have already moved.

- [ ] List who that will be. If someone should not get the email, stop here and sort that out first.

```bash
psql "$DB" <<'SQL'
SELECT c.name AS customer, c.email, m.booked_on, m.visit_on
FROM reports_live.moved_visits m
JOIN rj.job_occurrences o ON o.job_id = m.job_id AND o.occurrence_date = m.visit_on AND o.status IN ('unconfirmed', 'confirmed')
JOIN portal.recurringjob_links l ON l.remote_id = m.job_id AND l.kind IN ('booking', 'series')
JOIN portal.bookings b ON l.kind = CASE WHEN b.series_id IS NULL THEN 'booking' ELSE 'series' END AND l.local_id = COALESCE(b.series_id, b.id)
     AND (b.starts_at AT TIME ZONE 'America/Chicago')::date = m.booked_on
JOIN portal.work_orders w ON w.booking_id = b.id AND w.status = 'scheduled'
JOIN portal.customers c ON c.id = b.customer_id
WHERE b.cancelled_at IS NULL AND b.moved_starts_at IS NULL AND m.visit_on >= (now() AT TIME ZONE 'America/Chicago')::date
ORDER BY m.visit_on, c.name;
SQL
```

- [ ] Set `RECURRINGJOB_API_URL` and `RECURRINGJOB_API_KEY` (the portal's key from step 2), next to
      `RECURRINGJOB_DATABASE_URL` and `RECURRINGJOB_SCHEMA=rj`. Leave `TAX_RATE=0`.
- [ ] Start the new version. `/healthz` gives 200, and a test booking works.
- [ ] After two minutes, run the list again: it is empty. The log has no `email not sent` and no `"level":"ERROR"`.

## 7. Afterwards
- [ ] List visits that were cancelled, or due after their series ended, but that are still open in RecurringJob. It changes
      nothing; staff cancel what it lists.

```bash
psql "$DB" -f ReportsGO/db/portal/missed_cancellations.sql
```

- [ ] Only if the business does one visit at a time (one crew): switch on the check that refuses a taken time. Without
      it staff can put a job on a time a customer has booked. Read the time zone first and send the same one back.

```bash
curl -s -H "Authorization: Bearer $STAFF_KEY" "$RJ/settings"
curl -s -X PUT -H "Authorization: Bearer $STAFF_KEY" -H 'Content-Type: application/json' \
  -d '{"timezone":"THE SAME ZONE","oneVisitAtATime":true}' "$RJ/settings"
```

- [ ] Last of all, once the accountant has confirmed the rate: set `TAX_RATE` (such as `8.25`) in the portal and restart it.
      It applies to new estimates and invoices only.

## If something goes wrong
- **Start the previous version of the app again and leave the database as it is.** Going back to a version without API
  keys opens that service to every caller again. Go back on ReportsGO and DashboardGO together: the old DashboardGO sends
  no key, so the new ReportsGO refuses it.
- **Once `TAX_RATE` is set,** do not go back to a version from before December 23: it does not know about tax.
- **Never use these to go back:** `task migrate:down` in ReportsGO (it reverts every migration and deletes its data) and
  `cmd/migrate -drop` in RecurringJob_Go (it deletes the whole schema).
- **A migration that failed halfway** leaves `dirty` = `t`. Stop and find the cause before running anything else.
- **Restoring the backup is the last resort:** everything booked or paid since then is lost. Restore into new, empty
  databases, so the current ones stay as they are until the copy is checked. Then point the previous versions at them:

```bash
createdb --maintenance-db="$DB" shared_restored
createdb --maintenance-db="$DASH_DB" dashboard_restored
pg_restore --exit-on-error --no-owner -d 'postgres://USER:PASSWORD@HOST:5432/shared_restored?sslmode=disable' shared-before.dump
pg_restore --exit-on-error --no-owner -d 'postgres://USER:PASSWORD@HOST:5432/dashboard_restored?sslmode=disable' dashboard-before.dump
```

  `--no-owner` makes the user that restores the owner of everything, so use the user the services connect with.

## What was rehearsed
On 2026-12-29, on throwaway local databases with a few test bookings, steps 1 to 7 were run with the real tools and apps
from two starting points: the versions just before December 21 and those of December 23. The backup was restored into new
databases and the previous versions ran on them. They also ran on the upgraded database. With `TAX_RATE=8.25`, a new
invoice was taxed, an older draft kept its price, and the reports and dashboard showed the tax apart from revenue. Not
rehearsed: real data volumes, sending real email, Stripe, and starting versions older than those.
