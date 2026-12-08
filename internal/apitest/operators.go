package apitest

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// MakeOperator makes the identity's User, admitted to the Realm, one of
// its Operators behind the app's back, as wa_owner, by adding its
// Operator lookup row only: a stand-in for promoteOperator (ticket 04 of
// .scratch/realms), for tests that need a second Operator. No event is
// recorded, so a rebuild forgets it.
func (a *App) MakeOperator(t testing.TB, realm Realm, issuer, subject string) {
	t.Helper()

	conn, err := pgx.Connect(t.Context(), a.ownerURL)
	if err != nil {
		t.Fatalf("connect as owner: %v", err)
	}
	defer conn.Close(context.WithoutCancel(t.Context()))

	tag, err := conn.Exec(t.Context(), `INSERT INTO operators (realm_id, user_id, promoted_at)
		SELECT $1, user_id, now() FROM user_identities WHERE oidc_issuer = $2 AND oidc_subject = $3`,
		realm.ID, issuer, subject)
	if err != nil {
		t.Fatalf("make operator: %v", err)
	}

	if tag.RowsAffected() != 1 {
		t.Fatalf("make operator: no User for %s %s", issuer, subject)
	}
}
