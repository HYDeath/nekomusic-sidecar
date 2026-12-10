package main

import "testing"

func TestSplitBiliIDComposite(t *testing.T) {
	bv, au := splitBiliID("BV14X4y177TJ|1222226914")
	if bv != "BV14X4y177TJ" {
		t.Fatalf("bv=%q", bv)
	}
	if au != "1222226914" {
		t.Fatalf("au=%q", au)
	}
}

func TestSplitBiliIDPlainBV(t *testing.T) {
	bv, au := splitBiliID("BV1e44y1w7JJ")
	if bv != "BV1e44y1w7JJ" || au != "" {
		t.Fatalf("bv=%q au=%q", bv, au)
	}
}
