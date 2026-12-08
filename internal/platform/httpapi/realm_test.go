package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/platform/tenancy"
)

func TestTheRealmInThePathScopesTheRequest(t *testing.T) {
	t.Parallel()

	realm := uuid.New()

	for path, want := range map[string]uuid.UUID{
		PathPrefix + "/realms/" + realm.String():                                     realm,
		PathPrefix + "/realms/" + realm.String() + "/households":                     realm,
		PathPrefix + "/realms/" + realm.String() + "/households/" + uuid.NewString(): realm,
		PathPrefix + "/realms":                       uuid.Nil,
		PathPrefix + "/registrations":                uuid.Nil,
		PathPrefix + "/realms/not-a-uuid/households": uuid.Nil,
		"/realms/" + realm.String():                  uuid.Nil,
	} {
		var got uuid.UUID

		next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got, _ = tenancy.RealmFrom(r.Context())
		})

		realmScope(next).ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

		if got != want {
			t.Errorf("%s: Realm %s, want %s", path, got, want)
		}
	}
}
