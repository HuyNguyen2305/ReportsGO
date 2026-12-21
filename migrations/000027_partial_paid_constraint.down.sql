ALTER TABLE billing_documents DROP CONSTRAINT billing_documents_status_chk;
-- A partly paid invoice is still owed, so it goes back to sent.
UPDATE billing_documents SET status = 'sent' WHERE status = 'partial_paid';
ALTER TABLE billing_documents
    ADD CONSTRAINT billing_documents_status_chk CHECK (
        (parent_type = 'invoice' AND status IN ('draft', 'sent', 'paid', 'void'))
        OR (parent_type = 'estimate' AND status IN ('draft', 'sent', 'accepted', 'declined')));
