-- The last day whose visits already exist as jobs. Empty when not known; the portal's views fill it.
ALTER TABLE recurring_invoices ADD COLUMN generated_through date;
