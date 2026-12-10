-- A DOD session opened from DOPIMS never outlives the DOPIMS session it came from (owner's decision 10 Dec):
-- ValidateSession's expires_at (the DOPIMS JWT exp) is kept with the ticket, and the session opened from that ticket
-- ends at min(now + DOD_SESSION_HOURS, expires_at). NULL: DOPIMS sent none, the DOD default applies. Additive only.

ALTER TABLE dor_sso_ticket ADD COLUMN IF NOT EXISTS session_expires_at timestamptz;
