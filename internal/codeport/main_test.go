package codeport

import (
	"os"
	"testing"
)

// TestMain keeps the codeport suite deterministic and fast (sweep issue 4,
// v4.12). The cgc escape hatch (MARKTRAIL_TEST_NO_CGC=1) makes Status() report
// not-installed without shelling out, so the degrade-path tests run the same
// on every machine. Set MARKTRAIL_TEST_NO_CGC=0 to exercise the real cgc.
func TestMain(m *testing.M) {
	if _, ok := os.LookupEnv("MARKTRAIL_TEST_NO_CGC"); !ok {
		os.Setenv("MARKTRAIL_TEST_NO_CGC", "1")
	}
	os.Exit(m.Run())
}
