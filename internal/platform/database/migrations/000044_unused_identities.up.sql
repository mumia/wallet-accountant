-- Unused identities (ADR-0031, .scratch/invite-creates-account ticket 07):
-- the households.unused-identities sweep deletes the identities of claims
-- nobody can redeem any more, a while after they were claimed.
--
-- The folds keep when an Invitation was claimed. A Realm's bootstrap or
-- recovery Invitation can be reissued, which ends its claim, so it keeps
-- those claims too: a list of {issuer, subject, at}. An Invitation to a
-- Household is never reissued.
ALTER TABLE invitations
    ADD COLUMN claimed_at timestamptz,
    ADD COLUMN superseded_claims jsonb NOT NULL DEFAULT '[]';
ALTER TABLE household_invitations ADD COLUMN claimed_at timestamptz;

-- The lookup row says which Invitations have such claims, or may get them,
-- so the sweep finds them in instance scope without visiting every Realm
-- and Household. For rows from before this migration it can be true for a
-- redeemed Invitation, which the sweep then finds has none: it reads the
-- fold, rebuilt from the events because its schema version is older.
ALTER TABLE invitation_codes ADD COLUMN has_unsettled_claims boolean NOT NULL DEFAULT false;
UPDATE invitation_codes SET has_unsettled_claims = true WHERE claimed_subject IS NOT NULL;
CREATE INDEX invitation_codes_unsettled_idx ON invitation_codes (invitation_id) WHERE has_unsettled_claims;
