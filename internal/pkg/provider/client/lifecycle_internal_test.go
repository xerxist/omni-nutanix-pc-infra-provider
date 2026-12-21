// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package client

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const lifecycleID = "9a7f3771-a54f-4721-bd1f-2bf23d31db53"

func TestRecoveredVMAndMutation(t *testing.T) {
	t.Parallel()
	const path = "/ahv/config/vms"
	const fields = `"extId":"` + lifecycleID + `","name":"worker","biosUuid":"bios","cluster":{"extId":"cluster"}`
	reads := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + path:
			fmt.Fprint(w, `{"data":[{`+fields+`}]}`)
		case "GET " + path + "/" + lifecycleID:
			reads++
			w.Header().Set("ETag", fmt.Sprintf("version-%d", reads))
			fmt.Fprint(w, `{"data":{`+fields+`,"powerState":"OFF"}}`)
		case "POST " + path + "/" + lifecycleID + "/$actions/power-on", "POST " + path + "/" + lifecycleID + "/$actions/power-off", "DELETE " + path + "/" + lifecycleID:
			if r.Header.Get("If-Match") != "version-1" {
				t.Errorf("used a different VM version: %s", r.Header.Get("If-Match"))
			}
			w.WriteHeader(http.StatusPreconditionFailed)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c := &v4Client{base: server.URL, http: server.Client()}
	vm, err := c.FindVM(t.Context(), "worker", "bios", "cluster")
	if err != nil || vm == nil || vm.PowerState != "OFF" || vm.ETag != "version-1" {
		t.Fatalf("recovered VM = %+v, %v", vm, err)
	}
	for _, action := range []string{"power-on", "power-off", "delete"} {
		if _, err = c.changeVM(t.Context(), vm, action); err == nil || !strings.Contains(err.Error(), "412") {
			t.Errorf("%s lost precondition failure: %v", action, err)
		}
	}
}

func TestVMIdentityMismatch(t *testing.T) {
	t.Parallel()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{"extId":"6cd32414-71f4-4ca7-b2ba-a51bdcd259cc"}}`)
	}))
	defer server.Close()
	c := &v4Client{base: server.URL, http: server.Client()}
	if _, err := c.GetVM(t.Context(), lifecycleID); err == nil {
		t.Fatal("accepted another VM")
	}
}

func TestShortPrismPages(t *testing.T) {
	t.Parallel()
	for _, second := range []string{`[{"extId":"two","name":"dup"}]`, `[]`} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data := `[{"extId":"one","name":"dup"}]`
			if r.URL.Query().Get("$page") != "0" {
				data = second
			}
			fmt.Fprintf(w, `{"metadata":{"totalAvailableResults":2},"data":%s}`, data)
		}))
		c := &v4Client{base: server.URL, http: server.Client()}
		_, err := c.resolve(t.Context(), "/items", "item", Selector{Name: "dup"}, nil)
		server.Close()
		if err == nil {
			t.Fatal("accepted a partial list as a unique match")
		}
	}
}

func TestInvalidVMIDCannotConfirmAbsence(t *testing.T) {
	t.Parallel()
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	c := &v4Client{base: server.URL, http: server.Client()}
	for _, id := range []string{"malformed", "00000000-0000-0000-0000-000000000000"} {
		if _, err := c.GetVM(t.Context(), id); err == nil || c.IsNotFound(err) {
			t.Errorf("invalid ID treated as absent: %v", err)
		}
	}
}
