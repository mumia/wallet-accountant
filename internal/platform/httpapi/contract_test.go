package httpapi_test

import (
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
)

// The server mounts the API under httpapi.PathPrefix; the contract's only
// server is that path, on the origin the API shares with the UI (ADR-0021).
func TestContractServerIsThePathPrefix(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}

	var doc struct {
		Servers []struct {
			URL string `yaml:"url"`
		} `yaml:"servers"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}

	if len(doc.Servers) != 1 || doc.Servers[0].URL != "/api" {
		t.Errorf("servers = %+v, want only /api", doc.Servers)
	}

	if httpapi.PathPrefix != "/api" {
		t.Errorf("PathPrefix = %q, want /api", httpapi.PathPrefix)
	}
}

// The middleware honours Idempotency-Key on every POST whether or not the
// contract says so; this keeps the contract saying so for every new POST.
func TestEveryPostDeclaresIdempotencyKey(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}

	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `yaml:"operationId"`
			Parameters  []struct {
				Ref string `yaml:"$ref"`
			} `yaml:"parameters"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}

	posts := 0

	for path, ops := range doc.Paths {
		op, ok := ops["post"]
		if !ok {
			continue
		}

		posts++

		declared := false

		for _, p := range op.Parameters {
			if p.Ref == "#/components/parameters/IdempotencyKey" {
				declared = true
			}
		}

		if !declared {
			t.Errorf("POST %s (%s) doesn't declare the IdempotencyKey parameter", path, op.OperationID)
		}
	}

	if posts == 0 {
		t.Fatal("no POST operations found: is the contract's path right?")
	}
}

// A Realm the caller isn't admitted to answers 404 to every operation under
// it, so every one names the Realm in its path and documents that 404
// (ADR-0030). Households live in a Realm, so none is outside one.
func TestEveryRealmOperationNamesTheRealmAndDocuments404(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}

	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `yaml:"operationId"`
			Parameters  []struct {
				Ref string `yaml:"$ref"`
			} `yaml:"parameters"`
			Responses map[string]any `yaml:"responses"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}

	realmOps := 0

	for path, ops := range doc.Paths {
		if strings.HasPrefix(path, "/households") {
			t.Errorf("%s is outside a Realm; Household paths are under /realms/{realm_id}", path)
		}

		if !strings.HasPrefix(path, "/realms/{realm_id}") {
			continue
		}

		for method, op := range ops {
			realmOps++

			if len(op.Parameters) == 0 || op.Parameters[0].Ref != "#/components/parameters/RealmID" {
				t.Errorf("%s %s (%s) doesn't take RealmID as its first parameter", method, path, op.OperationID)
			}

			if _, ok := op.Responses["404"]; !ok {
				t.Errorf("%s %s (%s) doesn't document 404", method, path, op.OperationID)
			}
		}
	}

	if realmOps == 0 {
		t.Fatal("no operations under /realms/{realm_id}: is the contract's path right?")
	}
}
