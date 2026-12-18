package client_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/testhub"
)

func TestEnrollIgnoresFingerprintCase(t *testing.T) {
	h := testhub.New(t)
	code, _ := h.Server.Store.CreateCode("pc", store.Grant{Roles: []api.Role{api.RoleAgent}}, time.Minute)
	_, csr, _ := pki.NewKeyAndCSR("pc")
	fp := "SHA256:" + strings.ToUpper(strings.TrimPrefix(h.Fingerprint, "sha256:"))
	if _, err := client.Enroll(context.Background(), h.URL, " "+fp+" ", api.EnrollRequest{Code: code, Name: "pc", CSRPEM: string(csr)}); err != nil {
		t.Fatal(err)
	}
}
