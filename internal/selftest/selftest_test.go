package selftest

import "testing"

func TestSelftestSuite(t *testing.T) {
	n, err := Run()
	if err != nil {
		t.Fatalf("selftest failed: %v", err)
	}
	if n != 28 {
		t.Fatalf("expected 28 tests, ran %d", n)
	}
}
