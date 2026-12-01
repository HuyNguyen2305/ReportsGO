-- Development sample data mirroring the report screenshots (October 2026, plus the November screenshots).
-- WARNING: truncates every data table first. Never run against production.
-- Rows reference each other by natural keys (account/invoice/estimate numbers),
-- so the script does not depend on identity values.

TRUNCATE payments, invoice_items, recurring_invoices, billing_documents, jobs, service_locations,
         customer_phones, customers, items, service_types
    RESTART IDENTITY CASCADE;

-- Reference data ---------------------------------------------------------

INSERT INTO service_types (name) VALUES
    ('Bi-Monthly Service'), ('Initial Service'), ('Blank Service 123'),
    ('Full service'), ('Call Back Service');

-- Customers, phones, locations -------------------------------------------

INSERT INTO customers (account_number, display_name, email, created_at)
SELECT v.acct, v.display_name, v.email, v.created_at::timestamp AT TIME ZONE 'UTC'
FROM (VALUES
    ('5001',  'William Saliba',  'williamsaliba@yopmail.com', '2026-09-01'),
    ('5002',  'Alaba David',     'alaba123@yopmail.com',      '2026-09-01'),
    ('63689', 'Bukayo Saka',     'sakabukayo@yopmail.com',    '2026-09-14'),
    ('63701', 'PerfTest',        NULL,                        '2026-10-01'),
    ('63702', 'PerfTest2',       NULL,                        '2026-10-04'),
    ('63706', 'AAA1 ccc1',       'AAAA123@yopmail.com',       '2026-10-05'),
    ('63714', '#F Last Name',    'd@cm.co',                   '2026-10-05'),
    ('63716', '# D',             NULL,                        '2026-10-05'),
    ('63717', '# Â',             NULL,                        '2026-10-06'),
    ('63730', 'QA customer edited ad35e0', NULL,              '2026-10-08'),
    ('63733', 'Customer 1',      NULL,                        '2026-10-16')
) AS v(acct, display_name, email, created_at);

INSERT INTO customer_phones (customer_id, number)
SELECT c.id, v.number
FROM (VALUES
    ('63714', '012222222'),
    ('63706', '(098) 765-4321'),
    ('63689', '233960066'),
    ('5002',  '234325235234')
) AS v(acct, number)
JOIN customers c ON c.account_number = v.acct;

INSERT INTO service_locations (customer_id, address_line1, address_line2, city, state, postal_code)
SELECT c.id, v.line1, v.line2, v.city, v.state, v.zip
FROM (VALUES
    ('5001',  'West Loop 1604 South', '',   'San Antonio', 'TX', '78264'),
    ('5002',  '12 Alaba Street',      '',   'Austin',      'TX', '78701'),
    ('63689', '2 3, 4, 5 6',          '',   'Austin',      'TX', '78702'),
    ('63701', '1 Perf S',             '',   'Austin',      'TX', '78701'),
    ('63702', '3 Perf St 3 Perf St',  '',   'Austin',      'TX', '78701'),
    ('63706', 'Miami Beach Boardwalk 2', '', 'Miami',      'FL', '33139'),
    ('63714', 'S1 S2',                '',   'City',        'State', 'zip'),
    ('63716', 'Shearwood Forest Drive', '', 'Bridgeport',  'WV', '26330'),
    ('63717', '8 I, K, K z',          '',   '',            '',   ''),
    ('63730', '1 Main St',            '',   'Austin',      'TX', '73301'),
    ('63733', 'Ewald Drive 12322 East Freeway', '', 'Penfield', 'NY', '14625')
) AS v(acct, line1, line2, city, state, zip)
JOIN customers c ON c.account_number = v.acct;

-- Jobs --------------------------------------------------------------------

INSERT INTO jobs (customer_id, location_id, service_type_id, status, scheduled_at, invoice_value, created_at)
SELECT c.id, l.id, st.id, v.status::job_status, v.created_at::timestamp AT TIME ZONE 'UTC', v.value,
       v.created_at::timestamp AT TIME ZONE 'UTC'
FROM (VALUES
    ('63706', 'Blank Service 123',   'confirmed',   '2026-10-01 04:30', 0.00),
    ('63706', 'Blank Service 123',   'unconfirmed', '2026-10-01 05:27', 0.00),
    ('63701', 'Blank Service 123',   'confirmed',   '2026-10-01 11:07', 1.00),
    ('5001',  'Bi-Monthly Service',  'completed',   '2026-10-02 01:00', 65.00),
    ('5001',  'Bi-Monthly Service',  'completed',   '2026-10-02 04:09', 65.00),
    ('5001',  'Bi-Monthly Service',  'completed',   '2026-10-04 21:30', 65.00),
    ('5001',  'Bi-Monthly Service',  'completed',   '2026-10-04 21:30', 65.00),
    ('63702', 'Blank Service 123',   'unconfirmed', '2026-10-04 11:53', 0.00),
    ('63714', 'Blank Service 123',   'unconfirmed', '2026-10-05 02:38', 1.00),
    ('63706', 'Full service',        'completed',   '2026-10-05 06:21', 79.30),
    ('5001',  'Bi-Monthly Service',  'completed',   '2026-10-05 21:29', 65.00),
    ('5001',  'Bi-Monthly Service',  'completed',   '2026-10-06 10:19', 65.00),
    ('63706', 'Call Back Service',   'confirmed',   '2026-10-07 07:31', 10.33),
    ('63717', 'Bi-Monthly Service',  'confirmed',   '2026-10-07 09:25', 65.00),
    ('5001',  'Bi-Monthly Service',  'completed',   '2026-10-07 09:32', 65.00),
    ('63689', 'Bi-Monthly Service',  'confirmed',   '2026-10-07 23:34', 65.00),
    ('63689', 'Bi-Monthly Service',  'confirmed',   '2026-10-07 23:42', 65.00),
    ('63706', 'Bi-Monthly Service',  'completed',   '2026-10-08 04:30', 65.00),
    ('5001',  'Bi-Monthly Service',  'completed',   '2026-10-08 05:41', 65.00),
    ('63689', 'Initial Service',     'unconfirmed', '2026-10-08 14:25', 95.00),
    ('63689', 'Initial Service',     'unconfirmed', '2026-10-08 14:45', 95.00),
    ('63689', 'Initial Service',     'unconfirmed', '2026-10-09 09:00', 95.00)
) AS v(acct, service, status, created_at, value)
JOIN customers c          ON c.account_number = v.acct
JOIN service_locations l  ON l.customer_id = c.id
JOIN service_types st     ON st.name = v.service;

-- Seven more completed Bi-Monthly jobs for William Saliba (10/09 - 10/15).
INSERT INTO jobs (customer_id, location_id, service_type_id, status, scheduled_at, invoice_value, created_at)
SELECT c.id, l.id, st.id, 'completed', d, 65.00, d
FROM generate_series('2026-10-09 08:00+00'::timestamptz, '2026-10-15 08:00+00'::timestamptz, interval '1 day') AS d
CROSS JOIN customers c
JOIN service_locations l ON l.customer_id = c.id
CROSS JOIN service_types st
WHERE c.account_number = '5001' AND st.name = 'Bi-Monthly Service';

-- Invoices ----------------------------------------------------------------
-- job_id links to the customer's most recent job, when one exists.
INSERT INTO billing_documents (parent_type, document_number, customer_id, job_id, billing_email, document_date,
                               total, status)
SELECT 'invoice', v.num, c.id,
       (SELECT j.id FROM jobs j WHERE j.customer_id = c.id ORDER BY j.created_at DESC, j.id DESC LIMIT 1),
       c.email, v.inv_date::date, v.total, v.status::billing_status
FROM (VALUES
    ('84936', '5001',  '2026-10-26', 65.00, 'draft'),
    ('85030', '63714', '2026-10-21', 65.00, 'draft'),
    ('85011', '63706', '2026-10-15', 61.98, 'paid'),
    ('85010', '63706', '2026-10-15', 19.63, 'paid'),
    ('84942', '5001',  '2026-10-14', 60.00, 'draft'),
    ('85028', '63714', '2026-10-13', 66.00, 'draft'),
    ('85007', '5001',  '2026-10-13', 65.00, 'void'),
    ('84937', '5001',  '2026-10-12', 60.00, 'draft'),
    ('85009', '63706', '2026-10-12', 148.56, 'paid'),
    ('85000', '5001',  '2026-10-12', 65.00, 'paid'),
    ('85005', '63714', '2026-10-11', 152.26, 'paid'),
    ('85004', '63706', '2026-10-11', 138.63, 'paid'),
    ('84985', '5001',  '2026-10-11', 65.00, 'paid'),
    ('84979', '5001',  '2026-10-10', 65.00, 'paid'),
    ('84984', '63689', '2026-10-09', 95.00, 'draft'),
    ('84983', '63689', '2026-10-09', 95.00, 'draft'),
    ('84982', '63689', '2026-10-09', 95.00, 'draft'),
    ('84975', '5001',  '2026-10-09', 65.00, 'paid'),
    ('84890', '63689', '2026-09-24', 65.00, 'draft')
) AS v(num, acct, inv_date, total, status)
JOIN customers c ON c.account_number = v.acct;

-- Sent and deleted invoices, so the report's summary and every tab have data.
-- Outstanding for the three 'sent' invoices is 95.00 + (100.00 - 30.00 paid) + 99.00 = 264.00.
INSERT INTO billing_documents (parent_type, document_number, customer_id, job_id, billing_email, document_date,
                               total, status, deleted_at)
SELECT 'invoice', v.num, c.id,
       (SELECT j.id FROM jobs j WHERE j.customer_id = c.id ORDER BY j.created_at DESC, j.id DESC LIMIT 1),
       c.email, v.inv_date::date, v.total, v.status::billing_status, v.deleted_at::timestamptz
FROM (VALUES
    ('85031', '5001',  '2026-10-22', 95.00,  'sent',  NULL),
    ('85032', '63706', '2026-10-20', 100.00, 'sent',  NULL),
    ('85033', '63689', '2026-10-18', 99.00,  'sent',  NULL),
    ('85035', '63716', '2026-10-16', 25.00,  'draft', '2026-10-17')
) AS v(num, acct, inv_date, total, status, deleted_at)
JOIN customers c ON c.account_number = v.acct;

-- Partial payment on 85032 (30.00 of 100.00).
INSERT INTO payments (customer_id, invoice_id, method_type, amount, payment_date)
SELECT i.customer_id, i.id, 'check', 30.00, '2026-10-21'
FROM billing_documents i
WHERE i.parent_type = 'invoice' AND i.document_number = '85032';

-- Recurring invoices --------------------------------------------------------

INSERT INTO recurring_invoices (customer_id, frequency_unit, frequency_interval, weekday, occurrences,
                                action, status, total_value, started_on, next_invoice_id, next_invoice_date)
SELECT c.id, 'week', 1, 4, 3, 'send_by_email', 'active', 65.00, '2026-09-14', i.id, '2026-09-24'
FROM customers c
JOIN billing_documents i ON i.parent_type = 'invoice' AND i.document_number = '84890'
WHERE c.account_number = '63689';

-- Estimates ----------------------------------------------------------------

INSERT INTO billing_documents (parent_type, document_number, customer_id, billing_email, document_date, total)
SELECT 'estimate', v.num, c.id, c.email, v.est_date::date, v.total
FROM (VALUES
    ('123187', '63733', '2026-10-20', 24.40),
    ('123184', '63717', '2026-10-20', 24.40),
    ('123186', '63733', '2026-10-19', 24.40),
    ('123185', '63717', '2026-10-19', 24.40),
    ('123183', '63714', '2026-10-19', 24.40),
    ('123175', '63733', '2026-10-16', 24.40),
    ('123174', '63733', '2026-10-16', 24.40),
    ('123173', '63733', '2026-10-16', 24.40),
    ('123172', '63714', '2026-10-14', 24.40),
    ('123168', '63716', '2026-10-12', 24.40),
    ('123170', '63706', '2026-10-12', 24.40),
    ('123169', '63730', '2026-10-12', 24.40),
    ('123156', '63717', '2026-10-08', 0.00),
    ('123159', '5002',  '2026-10-08', 96.22),
    ('123158', '5002',  '2026-10-08', 3.00),
    ('123157', '5002',  '2026-10-08', 0.00),
    ('123155', '5001',  '2026-10-08', 80.60)
) AS v(num, acct, est_date, total)
JOIN customers c ON c.account_number = v.acct;

-- Estimates in other states, so every status and tab of the Estimates report has data.
INSERT INTO billing_documents (parent_type, document_number, customer_id, billing_email, document_date, total, status,
                               deleted_at)
SELECT 'estimate', v.num, c.id, c.email, v.est_date::date, v.total, v.status::billing_status,
       v.deleted_at::timestamptz
FROM (VALUES
    ('123188', '63733', '2026-10-21', 150.00, 'accepted', NULL),
    ('123189', '63717', '2026-10-21', 75.50,  'declined', NULL),
    ('123151', '63706', '2026-10-04', 10.00,  'draft',    '2026-10-05')
) AS v(num, acct, est_date, total, status, deleted_at)
JOIN customers c ON c.account_number = v.acct;

-- Payments ---------------------------------------------------------------------
-- Invoice payments (only for invoices that are paid).
INSERT INTO payments (customer_id, invoice_id, method_type, card_brand, card_last4, amount, payment_date)
SELECT i.customer_id, i.id, v.method::payment_method_type, v.brand, v.last4, i.total, v.pay_date::date
FROM (VALUES
    ('85009', 'cash',  NULL,     NULL,   '2026-10-15'),
    ('85004', 'card',  'Credit', '3222', '2026-10-15'),
    ('85010', 'card',  'Credit', '3222', '2026-10-15'),
    ('85011', 'card',  'Credit', '3222', '2026-10-15'),
    ('85000', 'check', NULL,     NULL,   '2026-10-12'),
    ('85005', 'card',  'Credit', '4242', '2026-10-11'),
    ('84985', 'check', NULL,     NULL,   '2026-10-11'),
    ('84979', 'check', NULL,     NULL,   '2026-10-10'),
    ('84975', 'check', NULL,     NULL,   '2026-10-08')
) AS v(num, method, brand, last4, pay_date)
JOIN billing_documents i ON i.parent_type = 'invoice' AND i.document_number = v.num;

-- Payments in other states, for the Payments report: every status, the "other" method, a second card
-- brand, a payment outside October and a deleted one. They sit on invoices that are already paid, so no
-- outstanding balance changes. Several share a date to exercise paging ties.
INSERT INTO payments (customer_id, invoice_id, method_type, card_brand, card_last4, amount, payment_date,
                      status, deleted_at)
SELECT i.customer_id, i.id, v.method::payment_method_type, v.brand, v.last4, v.amount, v.pay_date::date,
       v.status::payment_status, v.deleted_at::timestamptz
FROM (VALUES
    ('85009', 'other', NULL,    NULL,   12.50, '2026-10-16', 'pending',  NULL),
    ('85004', 'card',  'Visa',  '4242', 20.00, '2026-10-15', 'failed',   NULL),
    ('85010', 'card',  'Debit', '5555', 15.00, '2026-10-15', 'refunded', NULL),
    ('85000', 'check', NULL,    NULL,   10.00, '2026-09-30', 'paid',     NULL),
    ('85005', 'cash',  NULL,    NULL,    5.00, '2026-10-11', 'paid',     '2026-10-12 09:00:00+00')
) AS v(num, method, brand, last4, amount, pay_date, status, deleted_at)
JOIN billing_documents i ON i.parent_type = 'invoice' AND i.document_number = v.num;

-- More recurring invoices for the Recurring Invoices report: every status and action, every repeat unit, a
-- missing weekday / occurrence count / end date, a due date without an invoice yet, a next invoice, and two
-- that share a start date (paging ties). They are not linked from billing_documents, so the Invoices report
-- is unchanged.
INSERT INTO recurring_invoices (customer_id, frequency_unit, frequency_interval, weekday, occurrences,
                                action, status, total_value, started_on, ends_on, next_invoice_id, next_invoice_date)
SELECT c.id, v.unit::frequency_unit, v.every, v.weekday, v.occurrences, v.action::recurring_action,
       v.status::recurring_status, v.total, v.started::date, v.ends::date, i.id, v.next_date::date
FROM (VALUES
    ('63714', 'month', 1, NULL::smallint, NULL::int, 'create_only',   'paused', 120.00, '2026-08-03', NULL,         NULL,    NULL),
    ('63706', 'week',  2, 2::smallint,    6,         'send_by_email', 'failed', 48.50,  '2026-10-05', NULL,         '85032', '2026-10-19'),
    ('63717', 'year',  1, NULL::smallint, NULL::int, 'send_by_email', 'ended',  300.00, '2025-10-01', '2026-10-01', NULL,    NULL),
    ('63706', 'day',   3, NULL::smallint, 10,        'create_only',   'active', 15.00,  '2026-10-15', NULL,         NULL,    '2026-10-18'),
    ('63706', 'week',  1, 4::smallint,    NULL::int, 'send_by_email', 'active', 65.00,  '2026-09-14', NULL,         NULL,    '2026-09-24'),
    ('63733', 'month', 2, NULL::smallint, NULL::int, 'send_by_email', 'active', 99.99,  '2026-07-01', '2026-12-31', NULL,    '2026-11-01')
) AS v(acct, unit, every, weekday, occurrences, action, status, total, started, ends, next_number, next_date)
JOIN customers c ON c.account_number = v.acct
LEFT JOIN billing_documents i ON i.parent_type = 'invoice' AND i.document_number = v.next_number;

-- More jobs for the New Jobs report: a cancelled job (none above), a microsecond timestamp,
-- the first and the last instant of a UTC day, jobs just outside October (09-30 and 11-01) and two created at the
-- very same instant (paging ties). Timestamps are explicit UTC so the data does not depend on the database's time
-- zone. They are added after the invoices on purpose: an invoice links to its customer's most recent job at the
-- time it is created, so these do not change the Invoices report.
INSERT INTO jobs (customer_id, location_id, service_type_id, status, scheduled_at, invoice_value, created_at)
SELECT c.id, l.id, st.id, v.status::job_status, v.created_at::timestamptz, v.value, v.created_at::timestamptz
FROM (VALUES
    ('63733', 'Initial Service',    'cancelled',   '2026-10-22 08:15:30.123456+00', 95.00),
    ('63714', 'Full service',       'completed',   '2026-10-10 00:00:00+00',        79.30),
    ('63717', 'Call Back Service',  'confirmed',   '2026-10-10 23:59:59.999999+00', 10.33),
    ('63706', 'Bi-Monthly Service', 'completed',   '2026-09-30 23:00:00+00',        65.00),
    ('63706', 'Bi-Monthly Service', 'unconfirmed', '2026-11-01 00:00:00+00',        65.00),
    ('63733', 'Blank Service 123',  'confirmed',   '2026-10-12 06:00:00+00',         0.00),
    ('63714', 'Blank Service 123',  'confirmed',   '2026-10-12 06:00:00+00',         0.00),
    ('5001',  'Bi-Monthly Service', 'cancelled',   '2026-10-13 09:30:00+00',        65.00)
) AS v(acct, service, status, created_at, value)
JOIN customers c          ON c.account_number = v.acct
JOIN service_locations l  ON l.customer_id = c.id
JOIN service_types st     ON st.name = v.service;

-- More customers for the New Customers report: a microsecond timestamp, the first and the last instant of a UTC
-- day, customers just outside October (09-30 and 11-01), two created at the very same instant (paging ties),
-- and customers with and without an email and a phone (one has two phones: the report shows
-- the first). Timestamps are explicit UTC so the data does not depend on the database's time zone. They are
-- added last, so nothing above changes.
INSERT INTO customers (account_number, display_name, email, created_at)
SELECT v.acct, v.display_name, v.email, v.created_at::timestamptz
FROM (VALUES
    ('70001', 'Ada Lovelace',     'ada@example.com', '2026-10-22 08:15:30.123456+00'),
    ('70002', 'Boundary Start',   NULL, '2026-10-10 00:00:00+00'),
    ('70003', 'Boundary End',     'end@example.com', '2026-10-10 23:59:59.999999+00'),
    ('70004', 'September Last',   'sept@example.com', '2026-09-30 23:00:00+00'),
    ('70005', 'November First',   NULL, '2026-11-01 00:00:00+00'),
    ('70006', 'Tie One',          'tie@example.com', '2026-10-12 06:00:00+00'),
    ('70007', 'Tie Two',          NULL, '2026-10-12 06:00:00+00'),
    ('70008', 'Percent 50% Off',  'a_b@example.com', '2026-10-13 09:30:00+00')
) AS v(acct, display_name, email, created_at);

INSERT INTO customer_phones (customer_id, number)
SELECT c.id, v.number
FROM (VALUES
    (1, '70001', '555-0101'),
    (2, '70001', '555-0102'),
    (3, '70002', '555-0202'),
    (4, '70006', '555-0606'),
    (5, '70007', '555-0707')
) AS v(n, acct, number)
JOIN customers c ON c.account_number = v.acct
ORDER BY v.n;

-- One catalog item per service type.
INSERT INTO items (name)
SELECT name FROM service_types;
INSERT INTO items (name) VALUES ('Chemical Treatment'), ('Travel Fee');

-- Every invoice gets one line for the service of its job (Bi-Monthly Service when it has no job), and the two
-- extra items are added to a few paid invoices, so By Item has more than one row per invoice.
INSERT INTO invoice_items (invoice_id, item_id, line_total)
SELECT i.id, it.id, i.total
FROM billing_documents i
LEFT JOIN jobs j          ON j.id = i.job_id
LEFT JOIN service_types st ON st.id = j.service_type_id
JOIN items it             ON it.name = coalesce(st.name, 'Bi-Monthly Service')
WHERE i.parent_type = 'invoice';

INSERT INTO invoice_items (invoice_id, item_id, line_total)
SELECT i.id, it.id, round(v.qty * v.price, 2)
FROM (VALUES
    ('85009', 'Chemical Treatment', 2, 25.00),
    ('85004', 'Chemical Treatment', 1, 25.00),
    ('85005', 'Travel Fee',         1, 10.00),
    ('85000', 'Travel Fee',         2, 10.00)
) AS v(num, item, qty, price)
JOIN billing_documents i ON i.parent_type = 'invoice' AND i.document_number = v.num
JOIN items it            ON it.name = v.item;

-- Counties.
UPDATE service_locations SET county = 'Bexar County'  WHERE city = 'San Antonio';
UPDATE service_locations SET county = 'Travis County' WHERE city = 'Austin';
UPDATE service_locations SET county = 'Miami-Dade County' WHERE city = 'Miami';

-- William Saliba's cancelled job (created 2026-10-13 09:30) is deleted the next morning, so it is deleted after it was
-- created. The other cancelled job (63733, created 2026-10-22) stays live.
UPDATE jobs j SET deleted_at = '2026-10-14 09:00:00+00'
FROM customers c
WHERE c.id = j.customer_id AND c.account_number = '5001' AND j.status = 'cancelled';

-- A job nobody has scheduled yet (scheduled_at is NULL), outside the work pool, untagged and unassigned, worth nothing:
-- the Service Lookup default view lists it next to the month's jobs. It is created long before October so no date range
-- of the New Jobs report catches it, and it is added last so the other jobs keep their ids.
INSERT INTO jobs (customer_id, location_id, service_type_id, status, scheduled_at, invoice_value, created_at)
SELECT c.id, l.id, st.id, 'unconfirmed', NULL, 0.00, '2025-12-01 09:00:00+00'
FROM customers c
JOIN service_locations l ON l.customer_id = c.id
JOIN service_types st    ON st.name = 'Initial Service'
WHERE c.account_number = '63689';

-- The November screenshots (New Jobs, New Customers), so each report's default view (the current month)
-- has data. Customer #1 is created on 11-01, after the "November First" boundary customer; its address renders as
-- "1 2, 3, 4 5" (line 1, city, state zip). Added last, so no earlier id changes.
INSERT INTO customers (account_number, display_name, email, created_at)
VALUES ('63749', '#1', 'd@cm.co', '2026-11-01 12:00:00+00');

INSERT INTO customer_phones (customer_id, number)
SELECT id, '(012) 332-1211' FROM customers WHERE account_number = '63749';

INSERT INTO service_locations (customer_id, address_line1, city, state, postal_code)
SELECT id, '1 2', '3', '4', '5' FROM customers WHERE account_number = '63749';

-- One new Blank Service job each for # D and #1, unconfirmed,.
INSERT INTO jobs (customer_id, location_id, service_type_id, status, scheduled_at, invoice_value, created_at)
SELECT c.id, l.id, st.id, 'unconfirmed', v.created_at::timestamptz, 13.07, v.created_at::timestamptz
FROM (VALUES
    ('63716', '2026-11-02 01:30:00+00'),
    ('63749', '2026-11-02 03:42:00+00')
) AS v(acct, created_at)
JOIN customers c         ON c.account_number = v.acct
JOIN service_locations l ON l.customer_id = c.id
JOIN service_types st    ON st.name = 'Blank Service 123'
ORDER BY v.created_at;
