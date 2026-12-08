-- Realm Notifications (ADR-0030, .scratch/realms ticket 04): a Notification
-- with a Realm and no Household, about admission, which every Operator of
-- the Realm sees, with read state per User. They are Realm-scope rows, so
-- they get tables of their own beside the Household ones, with the
-- realm_isolation policy; the Notification fold store picks the table by
-- whether the transaction is set to a Household.
--
-- A Notification names the User it is about (member_id) and the Operator
-- who promoted, demoted or revoked them. promoted_by is NULL for a
-- promotion by a recovery Invitation (ticket 07); revoked_by is for
-- ADMISSION_REVOKED (ticket 06).

CREATE TABLE realm_notifications (
    realm_id        uuid        NOT NULL DEFAULT NULLIF(current_setting('app.realm_id', true), '')::uuid
                                REFERENCES realms (realm_id),
    notification_id uuid        PRIMARY KEY,
    kind            text        NOT NULL,
    member_id       uuid        NOT NULL,
    promoted_by     uuid,
    demoted_by      uuid,
    revoked_by      uuid,
    raised_at       timestamptz NOT NULL,
    version         bigint      NOT NULL,
    schema_version  int         NOT NULL,
    UNIQUE (realm_id, notification_id)
);

CREATE INDEX realm_notifications_realm_idx ON realm_notifications (realm_id, raised_at DESC, notification_id DESC);

-- Lookup row of the Realm Notification fold: one per User who marked it
-- read.
CREATE TABLE realm_notification_reads (
    realm_id        uuid NOT NULL DEFAULT NULLIF(current_setting('app.realm_id', true), '')::uuid,
    notification_id uuid NOT NULL,
    user_id         uuid NOT NULL,
    PRIMARY KEY (notification_id, user_id),
    FOREIGN KEY (realm_id, notification_id) REFERENCES realm_notifications (realm_id, notification_id)
);

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['realm_notifications', 'realm_notification_reads'] LOOP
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

GRANT SELECT, INSERT, UPDATE ON realm_notifications TO wa_app;
GRANT SELECT, INSERT, DELETE ON realm_notification_reads TO wa_app;
