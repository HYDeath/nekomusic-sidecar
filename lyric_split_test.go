package main

import "testing"

func TestSplitLyricPairKeepsSingleBlock(t *testing.T) {
	orig, trans := splitLyricPair("[00:01.00]hello\n[00:02.00]world")
	if orig == "" || trans != "" {
		t.Fatalf("orig=%q trans=%q", orig, trans)
	}
}

func TestSplitLyricPairSplitsTwoLrcBlocks(t *testing.T) {
	orig, trans := splitLyricPair("[00:01.00]hello\n\n[00:01.00]你好")
	if orig != "[00:01.00]hello" || trans != "[00:01.00]你好" {
		t.Fatalf("orig=%q trans=%q", orig, trans)
	}
}
