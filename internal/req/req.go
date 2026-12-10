// Package req ties tests to the Exciter requirements they prove.
package req

import "testing"

// Verifies records that the calling test proves the requirements keys.
// scripts/evidence.sh reads the marker from `go test -json` output.
func Verifies(t testing.TB, keys ...string) {
	t.Helper()
	for _, k := range keys {
		t.Logf("netmap-requirement: %s", k)
	}
}
