-- Sign-in from DOPIMS (docs/SSO_DOPIMS.md). The DOPIMS server asks DOD for a one-time ticket for a linked account
-- (dor_user.identity_issuer = 'dopims', external_subject = the DOPIMS user id); the browser then trades the ticket
-- for an ordinary DOD session on /sso/pims. Only the SHA-256 hash of a ticket is stored. A ticket is used once and
-- lives for minutes; spent and expired tickets are deleted when new ones are issued. Additive only.

CREATE TABLE IF NOT EXISTS dor_sso_ticket (
  ticket_hash text PRIMARY KEY,
  user_id     text NOT NULL REFERENCES dor_user(id) ON DELETE CASCADE,
  issuer      text NOT NULL,
  subject     text NOT NULL,
  return_url  text,
  created_at  timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz NOT NULL,
  used_at     timestamptz
);
CREATE INDEX IF NOT EXISTS dor_sso_ticket_expires_idx ON dor_sso_ticket (expires_at);
