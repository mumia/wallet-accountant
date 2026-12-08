-- Invitations to the Realm alone (ADR-0030, ticket 05 of .scratch/realms):
-- an Operator issues, lists and revokes them, so the Realm's Invitations
-- record who issued one, when, and when it was revoked, as
-- household_invitations does. The operator run mode's bootstrap and
-- recovery Invitations have no issuing User, so issued_by and issued_at
-- stay NULL for them.
ALTER TABLE invitations ADD COLUMN issued_by uuid;
ALTER TABLE invitations ADD COLUMN issued_at timestamptz;
ALTER TABLE invitations ADD COLUMN revoked_at timestamptz;

-- Listing a Realm's open Invitations, oldest first.
CREATE INDEX invitations_realm_open ON invitations (realm_id, issued_at, id)
    WHERE redeemed_by IS NULL AND revoked_at IS NULL AND issued_by IS NOT NULL;
