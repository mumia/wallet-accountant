-- Realm-scope stored responses (ADR-0030, conventions.md "Idempotency"). A
-- successful response to a request under a Realm's path and no Household's,
-- such as issuing a Realm Invitation, whose body holds its plaintext code,
-- belongs to that Realm: it is stored here, in the Realm's scope, with the
-- realm_isolation policy, never with the key in instance scope.
-- idempotency_keys names the Realm with no Household for such a response.

CREATE TABLE realm_idempotency_responses (
    realm_id     uuid  NOT NULL DEFAULT NULLIF(current_setting('app.realm_id', true), '')::uuid
                       REFERENCES realms (realm_id),
    key_id       text  NOT NULL,
    status       int   NOT NULL,
    content_type text,
    location     text,
    body         bytea NOT NULL,
    PRIMARY KEY (realm_id, key_id)
);

ALTER TABLE realm_idempotency_responses ENABLE ROW LEVEL SECURITY;
ALTER TABLE realm_idempotency_responses FORCE ROW LEVEL SECURITY;

CREATE POLICY realm_isolation ON realm_idempotency_responses
    USING (realm_id = NULLIF(current_setting('app.realm_id', true), '')::uuid)
    WITH CHECK (realm_id = NULLIF(current_setting('app.realm_id', true), '')::uuid);

GRANT SELECT, INSERT ON realm_idempotency_responses TO wa_app;
