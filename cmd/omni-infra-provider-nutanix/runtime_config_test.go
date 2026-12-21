// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package main

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestProvisionConcurrency checks the default, PROVISION_CONCURRENCY and that
// an explicit flag wins over it. Not parallel: it sets the environment.
func TestProvisionConcurrency(t *testing.T) {
	for _, tc := range []struct {
		name, env string
		flag      []string
		want      uint
		wantErr   string
	}{
		{name: "default", want: defaultProvisionConcurrency},
		{name: "environment", env: "2", want: 2},
		{name: "flag wins over environment", env: "2", flag: []string{"--provision-concurrency=3"}, want: 3},
		{name: "one at a time", env: "1", want: 1},
		{name: "zero", env: "0", wantErr: "at least 1"},
		{name: "zero flag", flag: []string{"--provision-concurrency=0"}, wantErr: "at least 1"},
		{name: "not a number", env: "four", wantErr: "PROVISION_CONCURRENCY must be a whole number"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PROVISION_CONCURRENCY", tc.env)
			t.Setenv("OMNI_SERVICE_ACCOUNT_KEY", "")

			var runtime runtimeConfig

			cmd := &cobra.Command{}
			cmd.Flags().UintVar(&runtime.provisionConcurrency, "provision-concurrency", defaultProvisionConcurrency, "")
			cmd.Flags().String("omni-service-account-key", "", "")
			cmd.Flags().Bool("insecure-skip-verify", false, "")
			cmd.Flags().Bool("registration-only", false, "")

			if err := cmd.ParseFlags(tc.flag); err != nil {
				t.Fatal(err)
			}

			err := applyRuntimeEnvironment(cmd, &runtime)

			switch {
			case tc.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("applyRuntimeEnvironment() = %v, want an error containing %q", err, tc.wantErr)
				}
			case err != nil:
				t.Fatalf("applyRuntimeEnvironment() = %v", err)
			case runtime.provisionConcurrency != tc.want:
				t.Fatalf("concurrency = %d, want %d", runtime.provisionConcurrency, tc.want)
			}
		})
	}
}
