-- Postgres cannot remove an enum value. 000027's down already turns every partial_paid invoice back into sent, so the
-- unused value is harmless.
SELECT 1;
