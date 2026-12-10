package main

import (
	"reflect"
	"testing"
)

func TestNormQuality(t *testing.T) {
	cases := map[string]string{"ExHigh": "exhigh", " lossless ": "lossless", "jymaster": "jymaster", "": "", "320k": ""}
	for in, want := range cases {
		if got := normQuality(in); got != want {
			t.Errorf("normQuality(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestQualityLadderWalksDown(t *testing.T) {
	want := []string{"lossless", "exhigh", "higher", "standard"}
	if got := qualityLadder("lossless"); !reflect.DeepEqual(got, want) {
		t.Fatalf("ladder = %v, want %v", got, want)
	}
	if got := qualityLadder("nope"); got != nil {
		t.Fatalf("unknown level ladder = %v, want nil", got)
	}
}

func TestQQQualityFiles(t *testing.T) {
	prefixes := func(fs []qqFile) []string {
		out := []string{}
		for _, f := range fs {
			out = append(out, f.prefix)
		}
		return out
	}
	if got := prefixes(qqQualityFiles("standard")); !reflect.DeepEqual(got, []string{"M500"}) {
		t.Errorf("standard = %v", got)
	}
	if got := prefixes(qqQualityFiles("higher")); !reflect.DeepEqual(got, []string{"M500"}) {
		t.Errorf("higher = %v (QQ has no 192k file)", got)
	}
	if got := prefixes(qqQualityFiles("exhigh")); !reflect.DeepEqual(got, []string{"M800", "M500"}) {
		t.Errorf("exhigh = %v", got)
	}
	if got := prefixes(qqQualityFiles("lossless")); !reflect.DeepEqual(got, []string{"F000", "M800", "M500"}) {
		t.Errorf("lossless = %v", got)
	}
	if got := prefixes(qqQualityFiles("jymaster")); !reflect.DeepEqual(got, []string{"AI00", "RS01", "F000", "M800", "M500"}) {
		t.Errorf("jymaster = %v", got)
	}
	// No quality: the request /url made before quality selection.
	if got := prefixes(qqQualityFiles("")); !reflect.DeepEqual(got, []string{"M800", "M500"}) {
		t.Errorf("default = %v", got)
	}
}

func TestLevelFromBitrate(t *testing.T) {
	cases := map[int]string{0: "", 128000: "standard", 192000: "higher", 320000: "exhigh", 320: "exhigh",
		999000: "lossless", 2304000: "hires"}
	for br, want := range cases {
		if got := levelFromBitrate(br); got != want {
			t.Errorf("levelFromBitrate(%d) = %q, want %q", br, got, want)
		}
	}
}

func TestLevelFromFileExtension(t *testing.T) {
	if got := levelFromFile("https://example.invalid/a/b/song.flac?x=1", 0); got != "lossless" {
		t.Fatalf("flac = %q", got)
	}
	if got := levelFromFile("https://example.invalid/song.mp3", 0); got != "" {
		t.Fatalf("mp3 without duration = %q", got)
	}
}

func TestHTTPSURL(t *testing.T) {
	if got := httpsURL("//p1.music.126.net/a.jpg"); got != "https://p1.music.126.net/a.jpg" {
		t.Fatal(got)
	}
	if got := httpsURL("http://thirdqq.qlogo.cn/x"); got != "https://thirdqq.qlogo.cn/x" {
		t.Fatal(got)
	}
}
