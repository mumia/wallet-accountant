package httpapi

import (
	"net/http"
	"regexp"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/platform/tenancy"
)

// realmPath matches the path of every operation under a Realm.
var realmPath = regexp.MustCompile(`^` + regexp.QuoteMeta(PathPrefix) + `/realms/([0-9a-fA-F-]{36})(?:/|$)`)

// realmScope is the request middleware of ADR-0030: it scopes every
// /realms/{realm_id}/… operation to the Realm in its path, which the
// application sets as app.realm_id on the request's transaction once it has
// resolved the caller's User and checked their Admission. A malformed ID
// scopes nothing: ogen refuses it.
func realmScope(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m := realmPath.FindStringSubmatch(r.URL.Path); m != nil {
			if realm, err := uuid.Parse(m[1]); err == nil {
				r = r.WithContext(tenancy.WithRealm(r.Context(), realm))
			}
		}

		next.ServeHTTP(w, r)
	})
}
