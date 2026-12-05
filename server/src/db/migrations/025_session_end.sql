-- One user, one device: sessions ended by a sign-in elsewhere (another device of the same user, or another user on
-- the same device) are remembered for a while by token hash, so that browser is told why it was signed out.
CREATE TABLE IF NOT EXISTS dor_session_end (
  token_hash text PRIMARY KEY,
  reason text NOT NULL CHECK (reason IN ('account', 'device')),
  ended_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS dor_session_end_ended_idx ON dor_session_end (ended_at);
