//go:build chart

package charttest

import (
	"slices"
	"strings"
	"testing"
)

func withProvisioning() []string {
	return append(minimal.files(), values("identity-provisioning")...)
}

func TestIdentityProvisioningIsOffByDefault(t *testing.T) {
	t.Parallel()
	for _, o := range render(t, minimal.files()) {
		for _, c := range containers(o) {
			for name := range env(c) {
				if strings.HasPrefix(name, "WA_IDP_") {
					t.Errorf("%s/%s has %s", o.Str("kind"), o.Str("metadata.name"), name)
				}
			}
		}
	}
}

func TestIdentityProvisioningConfiguresTheApp(t *testing.T) {
	t.Parallel()
	e := env(containers(render(t, withProvisioning()).Get(t, "Deployment", "wa-wallet-accountant-all"))[0])

	ref := e["WA_IDP_PROVISIONING_TOKEN"].Map("valueFrom.secretKeyRef")
	if ref.Str("name") != "wa-provisioner" || ref.Str("key") != "pat" {
		t.Errorf("WA_IDP_PROVISIONING_TOKEN from %v, want key pat of Secret wa-provisioner", ref)
	}
	// A generated organisation ID is all digits, and must stay a string.
	if got := e["WA_IDP_USERS_ORG_ID"].Str("value"); got != "406578388988330017" {
		t.Errorf("WA_IDP_USERS_ORG_ID = %q", got)
	}
	// The app defaults it to the issuer.
	if _, ok := e["WA_IDP_API_URL"]; ok {
		t.Error("WA_IDP_API_URL is set without identityProvisioning.apiUrl")
	}

	e = env(containers(render(t, withProvisioning(), "identityProvisioning.apiUrl=https://idp.example.test").
		Get(t, "Deployment", "wa-wallet-accountant-all"))[0])
	if got := e["WA_IDP_API_URL"].Str("value"); got != "https://idp.example.test" {
		t.Errorf("WA_IDP_API_URL = %q", got)
	}
}

// The token can delete app users, so only what uses it gets it: the API, and
// the worker, which deletes the users nobody uses.
func TestOnlyTheAppGetsTheProvisioningToken(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		sets []string
		want []string
	}{
		{nil, []string{"Deployment/wa-wallet-accountant-all"}},
		{[]string{"app.runModes={api,worker}"}, []string{
			"Deployment/wa-wallet-accountant-api", "Deployment/wa-wallet-accountant-worker",
		}},
		{[]string{"operatorPod.mode=bootstrap"}, []string{"Deployment/wa-wallet-accountant-all"}},
	} {
		var with []string
		for _, o := range render(t, withProvisioning(), tc.sets...) {
			for _, c := range containers(o) {
				if _, ok := env(c)["WA_IDP_PROVISIONING_TOKEN"]; ok {
					with = append(with, o.Str("kind")+"/"+o.Str("metadata.name"))
				}
			}
		}
		if !slices.Equal(with, tc.want) {
			t.Errorf("%v: the token is given to %v, want %v", tc.sets, with, tc.want)
		}
	}
}
