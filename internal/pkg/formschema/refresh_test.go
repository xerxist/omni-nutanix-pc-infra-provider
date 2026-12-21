// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package formschema

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go.uber.org/zap"

	"github.com/xerxist/omni-nutanix-pc-infra-provider/internal/pkg/provider/client"
)

const testBase = `{"type":"object","properties":{"cluster_name":{"type":"string"},"cpu":{"type":"integer"}}}`

func TestRefresher(t *testing.T) {
	t.Parallel()

	clusters := []string{"cluster-a"}

	var published []string

	checkErr := error(nil)

	r := &Refresher{
		Base:    testBase,
		Collect: func(context.Context) *client.Inventory { return &client.Inventory{Clusters: clusters} },
		Check:   func(string) error { return checkErr },
		Publish: func(_ context.Context, s string) error {
			published = append(published, s)

			return nil
		},
		Logger: zap.NewNop(),
	}

	initial := r.Initial(context.Background())
	if !strings.Contains(initial, `"cluster-a"`) || !strings.Contains(initial, `""`) {
		t.Fatalf("initial schema has no cluster list:\n%s", initial)
	}

	// Nothing changed: nothing is written to Omni.
	if err := r.Refresh(context.Background()); err != nil || len(published) != 0 {
		t.Fatalf("unchanged: published %d, err %v", len(published), err)
	}

	clusters = []string{"cluster-a", "cluster-b"}

	if err := r.Refresh(context.Background()); err != nil || len(published) != 1 || !strings.Contains(published[0], `"cluster-b"`) {
		t.Fatalf("new cluster: published %v, err %v", published, err)
	}

	// A schema Omni could not compile is never published.
	clusters = []string{"cluster-c"}
	checkErr = errors.New("bad schema")

	if err := r.Refresh(context.Background()); err == nil || len(published) != 1 {
		t.Fatalf("bad schema: published %d, err %v", len(published), err)
	}

	// At start, a failed check falls back to the schema without lists.
	if got := r.Initial(context.Background()); got != testBase {
		t.Errorf("initial with a bad schema = %s", got)
	}
}

// TestRefresherNilInventory checks that an inventory read that returns nothing
// gives the schema without lists rather than a crash.
func TestRefresherNilInventory(t *testing.T) {
	t.Parallel()

	r := &Refresher{
		Base:    testBase,
		Collect: func(context.Context) *client.Inventory { return nil },
		Check:   func(string) error { return nil },
		Publish: func(context.Context, string) error { return nil },
		Logger:  zap.NewNop(),
	}

	if got := r.Initial(context.Background()); strings.Contains(got, "enum") {
		t.Errorf("schema from an empty inventory has lists:\n%s", got)
	}
}
