// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package formschema

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/cosi-project/runtime/pkg/safe"
	"github.com/cosi-project/runtime/pkg/state"
	"github.com/siderolabs/omni/client/pkg/omni/resources/infra"
	"go.uber.org/zap"

	"github.com/xerxist/omni-nutanix-pc-infra-provider/internal/pkg/provider/client"
)

// collectTimeout bounds one inventory read, so a hanging Prism Central cannot
// stall the provider start or pile up refreshes.
const collectTimeout = 2 * time.Minute

// Publish writes schema into the provider's status in Omni, which is where the
// Omni UI reads the machine class form from.
func Publish(ctx context.Context, st state.State, providerID, schema string) error {
	_, err := safe.StateUpdateWithConflicts(ctx, st, infra.NewProviderStatus(providerID).Metadata(),
		func(res *infra.ProviderStatus) error {
			res.TypedSpec().Value.Schema = schema

			return nil
		})

	return err
}

// Refresher keeps the published schema in line with Prism Central.
type Refresher struct {
	// Base is the schema without enum lists.
	Base string
	// Collect reads the Prism Central names.
	Collect func(ctx context.Context) *client.Inventory
	// Check rejects a schema Omni could not compile.
	Check func(schema string) error
	// Publish writes a schema to Omni.
	Publish func(ctx context.Context, schema string) error
	Logger  *zap.Logger

	// published is the schema Omni has, so an unchanged one is not written again.
	published string
	// failed is the list of names that could not be read last time, so a
	// lasting failure, such as a missing permission, is logged once.
	failed []string
}

// Initial returns the schema to start the provider with: filled from Prism
// Central as far as it can be read, otherwise Base.
func (r *Refresher) Initial(ctx context.Context) string {
	schema, err := r.build(ctx)
	if err != nil {
		r.Logger.Warn("starting without Prism Central names in the machine class form", zap.Error(err))

		schema = r.Base
	}

	r.published = schema

	return schema
}

// Run refreshes the schema every interval until ctx ends.
func (r *Refresher) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := r.Refresh(ctx); err != nil && ctx.Err() == nil {
				r.Logger.Warn("failed to refresh the machine class form", zap.Error(err))
			}
		}
	}
}

// Refresh reads Prism Central and publishes the schema when it changed.
func (r *Refresher) Refresh(ctx context.Context) error {
	schema, err := r.build(ctx)
	if err != nil {
		return err
	}

	if schema == r.published {
		return nil
	}

	if err = r.Publish(ctx, schema); err != nil {
		return fmt.Errorf("failed to publish the machine class form: %w", err)
	}

	r.published = schema

	r.Logger.Info("updated the machine class form with the names in Prism Central")

	return nil
}

func (r *Refresher) build(ctx context.Context) (string, error) {
	collectCtx, cancel := context.WithTimeout(ctx, collectTimeout)
	defer cancel()

	inv := r.Collect(collectCtx)
	if inv == nil {
		inv = &client.Inventory{}
	}
	r.logFailures(inv)

	schema, err := Build(r.Base, inv)
	if err != nil {
		return "", err
	}

	if err = r.Check(schema); err != nil {
		return "", fmt.Errorf("the machine class form with Prism Central names is invalid: %w", err)
	}

	return schema, nil
}

// logFailures logs the lists that could not be read, when that set changes.
// Their dropdowns are left out; the fields stay free text.
func (r *Refresher) logFailures(inv *client.Inventory) {
	failed := slices.Sorted(maps.Keys(inv.Failed))
	if slices.Equal(failed, r.failed) {
		return
	}

	r.failed = failed

	for _, kind := range failed {
		r.Logger.Warn("machine class form shows "+kind+" as free text: cannot read them from Prism Central",
			zap.Error(inv.Failed[kind]))
	}
}
