// Package tenancy carries the Realm a request names in its path through the
// request's context (ADR-0030). The HTTP API's request middleware sets it
// for every /realms/{realm_id}/… operation; the application services read
// it to set app.realm_id on the request's transaction, after checking the
// caller's Admission to it.
package tenancy

import (
	"context"

	"github.com/google/uuid"
)

type realmKey struct{}

// WithRealm returns ctx carrying the Realm the request names.
func WithRealm(ctx context.Context, realm uuid.UUID) context.Context {
	return context.WithValue(ctx, realmKey{}, realm)
}

// RealmFrom returns the Realm the request of ctx names, if it names one.
func RealmFrom(ctx context.Context) (uuid.UUID, bool) {
	realm, ok := ctx.Value(realmKey{}).(uuid.UUID)

	return realm, ok && realm != uuid.Nil
}
