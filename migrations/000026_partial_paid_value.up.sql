-- An invoice can now be partial_paid. The value is only added here: a new enum value cannot be used in the transaction
-- that adds it, so the check constraint that allows it is in 000027. Adding a value (not swapping the type, as 000009
-- did) leaves the type in place, so the portal views, which are typed with it, need no rebuild.
ALTER TYPE billing_status ADD VALUE IF NOT EXISTS 'partial_paid' AFTER 'sent';
