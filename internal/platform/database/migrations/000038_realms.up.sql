-- Realms: the Realm is the tenant (ADR-0030, .scratch/realms ticket 02).
-- Every row and every event now carries its Realm, and row-level security
-- checks it in three nested scopes, read from two transaction-local
-- settings, app.realm_id and app.household_id:
--
-- * instance scope (neither set): users, their identity lookup, the
--   Invitation code lookup, the Realm registry and the idempotency keys;
-- * Realm scope (app.realm_id set): the rows of that Realm with no
--   Household, such as the Realm fold, Admissions, Operators, the Realm's
--   Invitations and its list of Households;
-- * Household scope (both set): that Household's rows, and the Realm rows of
--   its Realm.
--
-- The single-tenant data is not migrated: this migration empties every
-- table, the event store included, as ADR-0030 decided.

TRUNCATE
    event_store, watermill_offsets_events, processed_events,
    invitations, invitation_codes, users, user_identities,
    households, household_members, categories, user_households,
    idempotency_keys, idempotency_responses,
    accounts, connections,
    account_months, ledger_transactions, account_postings, statement_imports, imported_transactions,
    notifications, notification_reads, household_invitations,
    matches, rules, rule_applications, rule_application_items,
    budgets, budget_actual_postings, scheduled_transactions, occurrence_settlements;

-- The event store. realmid is NULL for instance-level events; householdid
-- is NULL for instance-level and Realm-level events. An instance-level
-- event is visible only while neither setting is set, a Realm-level one
-- while its Realm is set, a Household's while its Realm and Household are.
ALTER TABLE event_store ADD COLUMN realmid uuid;
ALTER TABLE event_store ADD CONSTRAINT event_store_household_has_realm CHECK (householdid IS NULL OR realmid IS NOT NULL);

DROP POLICY household_or_instance ON event_store;

CREATE POLICY realm_household_or_instance ON event_store
    USING (
        (realmid IS NULL AND householdid IS NULL
            AND NULLIF(current_setting('app.realm_id', true), '') IS NULL
            AND NULLIF(current_setting('app.household_id', true), '') IS NULL)
        OR (realmid = NULLIF(current_setting('app.realm_id', true), '')::uuid
            AND (householdid IS NULL OR householdid = NULLIF(current_setting('app.household_id', true), '')::uuid))
    )
    WITH CHECK (
        (realmid IS NULL AND householdid IS NULL
            AND NULLIF(current_setting('app.realm_id', true), '') IS NULL
            AND NULLIF(current_setting('app.household_id', true), '') IS NULL)
        OR (realmid = NULLIF(current_setting('app.realm_id', true), '')::uuid
            AND (householdid IS NULL OR householdid = NULLIF(current_setting('app.household_id', true), '')::uuid))
    );

-- The Realm registry, in instance scope: every Realm, so that the realms
-- run mode can list them and time-driven sweeps can visit each one. The
-- name is NULL until the bootstrap Invitation is redeemed.
CREATE TABLE realms (
    realm_id   uuid        PRIMARY KEY,
    name       text,
    created_at timestamptz NOT NULL
);

GRANT SELECT, INSERT, UPDATE ON realms TO wa_app;

-- Instance scope: the four tables that belong to no Realm, and the
-- idempotency keys, which are reserved before a request's scope is known.
-- users loses the Instance administrator, which no longer exists.
ALTER TABLE users DROP COLUMN is_instance_administrator;

-- The Realm a code admits to, as data: whoever redeems a code doesn't know
-- its Realm yet, so the lookup stays in instance scope.
ALTER TABLE invitation_codes ADD COLUMN realm_id uuid;

-- The Realm of the stored response, beside its Household.
ALTER TABLE idempotency_keys ADD COLUMN realm_id uuid;

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['invitation_codes', 'users', 'user_identities', 'idempotency_keys'] LOOP
        EXECUTE format('DROP POLICY instance_scope_only ON %I', t);
    END LOOP;

    FOREACH t IN ARRAY ARRAY['realms', 'invitation_codes', 'users', 'user_identities', 'idempotency_keys'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format($p$
            CREATE POLICY instance_scope_only ON %I
                USING (NULLIF(current_setting('app.realm_id', true), '') IS NULL
                    AND NULLIF(current_setting('app.household_id', true), '') IS NULL)
                WITH CHECK (NULLIF(current_setting('app.realm_id', true), '') IS NULL
                    AND NULLIF(current_setting('app.household_id', true), '') IS NULL)
        $p$, t);
    END LOOP;
END
$$;

-- Households: every Household belongs to one Realm for its whole life.
-- (realm_id, household_id) is the key every Household-scoped row refers to,
-- so no row can point at a Household in another Realm.
--
-- Every realm_id defaults to the transaction's Realm, so the adapters write
-- it without naming it; the policies still check it on every write.
ALTER TABLE households
    ADD COLUMN realm_id uuid NOT NULL DEFAULT NULLIF(current_setting('app.realm_id', true), '')::uuid
        REFERENCES realms (realm_id),
    ADD CONSTRAINT households_realm_key UNIQUE (realm_id, household_id);

-- The Realm-scope tables.

-- The Realm fold (ADR-0030): its name and when it was created. Its
-- Operators are lookup rows in operators.
CREATE TABLE realm_folds (
    realm_id       uuid        PRIMARY KEY REFERENCES realms (realm_id),
    name           text,
    created_at     timestamptz NOT NULL,
    version        bigint      NOT NULL,
    schema_version int         NOT NULL
);

CREATE TABLE operators (
    realm_id    uuid        NOT NULL REFERENCES realm_folds (realm_id),
    user_id     uuid        NOT NULL,
    promoted_at timestamptz NOT NULL,
    PRIMARY KEY (realm_id, user_id)
);

-- The Admission fold: one per Realm and User.
CREATE TABLE admissions (
    realm_id       uuid        NOT NULL REFERENCES realms (realm_id),
    id             uuid        NOT NULL UNIQUE,
    user_id        uuid        NOT NULL,
    granted_at     timestamptz NOT NULL,
    version        bigint      NOT NULL,
    schema_version int         NOT NULL,
    PRIMARY KEY (realm_id, user_id)
);

GRANT SELECT, INSERT, UPDATE ON realm_folds, admissions TO wa_app;
GRANT SELECT, INSERT, DELETE ON operators TO wa_app;

-- The bootstrap Invitation of each Realm (and, later, its recovery and
-- Realm Invitations) now belongs to its Realm. Its kind replaces the role
-- an Invitation granted.
ALTER TABLE invitations RENAME COLUMN role TO kind;
ALTER TABLE invitations ADD COLUMN realm_id uuid NOT NULL DEFAULT NULLIF(current_setting('app.realm_id', true), '')::uuid
    REFERENCES realms (realm_id);

-- The Realm's list of Households, by User.
ALTER TABLE user_households ADD COLUMN realm_id uuid NOT NULL
    DEFAULT NULLIF(current_setting('app.realm_id', true), '')::uuid;
ALTER TABLE user_households DROP CONSTRAINT user_households_pkey;
ALTER TABLE user_households ADD PRIMARY KEY (realm_id, user_id, household_id);
ALTER TABLE user_households ADD FOREIGN KEY (realm_id, household_id) REFERENCES households (realm_id, household_id);

DO $$
DECLARE
    t text;
BEGIN
    DROP POLICY instance_scope_only ON invitations;
    DROP POLICY instance_scope_only ON user_households;

    FOREACH t IN ARRAY ARRAY['realm_folds', 'operators', 'admissions', 'invitations', 'user_households'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format($p$
            CREATE POLICY realm_isolation ON %I
                USING (realm_id = NULLIF(current_setting('app.realm_id', true), '')::uuid)
                WITH CHECK (realm_id = NULLIF(current_setting('app.realm_id', true), '')::uuid)
        $p$, t);
    END LOOP;
END
$$;

ALTER TABLE realm_folds ALTER COLUMN realm_id SET DEFAULT NULLIF(current_setting('app.realm_id', true), '')::uuid;
ALTER TABLE operators ALTER COLUMN realm_id SET DEFAULT NULLIF(current_setting('app.realm_id', true), '')::uuid;
ALTER TABLE admissions ALTER COLUMN realm_id SET DEFAULT NULLIF(current_setting('app.realm_id', true), '')::uuid;

-- The Household-scope tables: each gains realm_id and the composite foreign
-- key, and its policy now checks both settings.
ALTER TABLE household_members DROP CONSTRAINT household_members_household_id_fkey;

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'households', 'household_members', 'categories', 'idempotency_responses', 'accounts', 'connections',
        'account_months', 'ledger_transactions', 'account_postings', 'statement_imports', 'imported_transactions',
        'notifications', 'notification_reads', 'household_invitations', 'matches', 'rules', 'rule_applications',
        'rule_application_items', 'budgets', 'budget_actual_postings', 'scheduled_transactions',
        'occurrence_settlements'
    ] LOOP
        IF t <> 'households' THEN
            EXECUTE format($q$
                ALTER TABLE %I
                    ADD COLUMN realm_id uuid NOT NULL DEFAULT NULLIF(current_setting('app.realm_id', true), '')::uuid,
                    ADD FOREIGN KEY (realm_id, household_id) REFERENCES households (realm_id, household_id)
            $q$, t);
        END IF;

        EXECUTE format('DROP POLICY household_isolation ON %I', t);
        EXECUTE format($p$
            CREATE POLICY household_isolation ON %I
                USING (realm_id = NULLIF(current_setting('app.realm_id', true), '')::uuid
                    AND household_id = NULLIF(current_setting('app.household_id', true), '')::uuid)
                WITH CHECK (realm_id = NULLIF(current_setting('app.realm_id', true), '')::uuid
                    AND household_id = NULLIF(current_setting('app.household_id', true), '')::uuid)
        $p$, t);
    END LOOP;
END
$$;
