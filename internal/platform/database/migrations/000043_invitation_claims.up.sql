-- Claiming an Invitation (ADR-0031, .scratch/invite-creates-account ticket
-- 02): creating an account from an Invitation reserves it for the new OIDC
-- identity, before that identity exists. The fold rows keep the identity,
-- in the Invitation's own scope.
--
-- The lookup row keeps it too, in instance scope: someone redeeming the
-- Invitation they claimed sends no code, so their identity leads to it. The
-- app chooses each subject, so an identity claims at most one Invitation.

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['invitations', 'household_invitations', 'invitation_codes'] LOOP
        EXECUTE format($q$
            ALTER TABLE %I
                ADD COLUMN claimed_issuer text,
                ADD COLUMN claimed_subject text,
                ADD CONSTRAINT %I CHECK ((claimed_issuer IS NULL) = (claimed_subject IS NULL))
        $q$, t, t || '_claim_is_whole');
    END LOOP;
END
$$;

CREATE UNIQUE INDEX invitation_codes_claim_idx ON invitation_codes (claimed_issuer, claimed_subject);
