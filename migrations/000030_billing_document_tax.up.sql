-- The sales tax included in total. The portal's views fill it; documents without tax hold 0.
ALTER TABLE billing_documents ADD COLUMN tax numeric(12, 2) NOT NULL DEFAULT 0 CHECK (tax >= 0 AND tax <= total);
