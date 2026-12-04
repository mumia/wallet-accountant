-- Households: "missing payment" Notifications (.scratch/scheduled-transactions,
-- ticket 05). One is raised per Overdue Occurrence of a Scheduled
-- transaction with no suggested Match, by the hourly planning.missing-payments
-- sweep. It names the Occurrence (its Scheduled transaction and date), the
-- amount expected on it in the Account's currency, and the Scheduled
-- transaction's name when it was raised; account_id is the Account.
ALTER TABLE notifications
    ADD COLUMN scheduled_transaction_id uuid,
    ADD COLUMN occurrence_date          date,
    ADD COLUMN expected_amount          numeric,
    ADD COLUMN expected_currency        text,
    ADD COLUMN name                     text;

-- These Notifications' IDs are name-based (UUIDv5) of the Occurrence, so
-- that it raises one at most: notification_id no longer orders by when a
-- Notification was raised, and the list orders by raised_at instead.
DROP INDEX notifications_household_idx;
CREATE INDEX notifications_household_idx ON notifications (household_id, raised_at DESC, notification_id DESC);
