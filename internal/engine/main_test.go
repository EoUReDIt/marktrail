package engine

import (
	"os"
	"testing"
)

// TestMain makes the engine test suite fast by default (sweep issue 4, v4.12).
//
// The cgc trigger chain inside StartChange/VerifyChange costs ~15-20s per test
// (real cgc index/stats), which pushed "go test ./..." past 500s. The code
// graph is advisory by design, so the suite runs with MARKTRAIL_TEST_NO_CGC=1
// unless the developer explicitly opts in:
//
//   - default (unset):        cgc treated as absent  -> fast inner loop
//   - MARKTRAIL_TEST_NO_CGC=0: cgc real               -> full regression run
//
// The trusted `test` check in .changes/config.json still runs the FULL suite
// with cgc real (the gate is the authority); this only speeds the inner loop.
// A developer who wants the slow path explicitly: $env:MARKTRAIL_TEST_NO_CGC="0".
func TestMain(m *testing.M) {
	if _, ok := os.LookupEnv("MARKTRAIL_TEST_NO_CGC"); !ok {
		os.Setenv("MARKTRAIL_TEST_NO_CGC", "1")
	}
	os.Exit(m.Run())
}
