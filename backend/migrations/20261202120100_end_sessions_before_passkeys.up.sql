-- Ends every session that existed before passkeys became mandatory.
--
-- Those sessions have no verified_at, so they reach only the passkey step, but with the long expiry
-- they were issued with. A password-step session must end after 10 minutes, so everybody signs in
-- again and passes the new step from a fresh, short-lived session.
DELETE FROM sessions WHERE verified_at IS NULL;
