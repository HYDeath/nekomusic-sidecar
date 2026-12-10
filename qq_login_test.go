package main

import "testing"

func TestQQMusicKeyAndUIN(t *testing.T) {
	cookie := "uin=o0123456789; qm_keyst=; qqmusic_key=abc123; p_skey="
	if got := qqMusicKey(cookie); got != "abc123" {
		t.Fatalf("music key = %q", got)
	}
	if got := qqCookieUIN(cookie); got != "123456789" {
		t.Fatalf("uin = %q", got)
	}
	if got := qqMusicKey("uin=1; superkey=x"); got != "" {
		t.Fatalf("empty cookie key = %q", got)
	}
}

func TestQQGTK(t *testing.T) {
	if got := qqGTK(""); got != 5381 {
		t.Fatalf("gtk of empty = %d", got)
	}
	if got := qqGTK("a"); got != (5381+(5381<<5)+97)&0x7fffffff {
		t.Fatalf("gtk of a = %d", got)
	}
}
