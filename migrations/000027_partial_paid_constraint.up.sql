ALTER TABLE billing_documents DROP CONSTRAINT billing_documents_status_chk;
ALTER TABLE billing_documents
    ADD CONSTRAINT billing_documents_status_chk CHECK (
        (parent_type = 'invoice' AND status IN ('draft', 'sent', 'partial_paid', 'paid', 'void'))
        OR (parent_type = 'estimate' AND status IN ('draft', 'sent', 'accepted', 'declined')));
