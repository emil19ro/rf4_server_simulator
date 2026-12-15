package store

import "testing"

func TestBanNoticeEnglish(t *testing.T) {
	if got, want := BanLanguage("EN"), "en"; got != want {
		t.Fatalf("BanLanguage(EN)=%q, want %q", got, want)
	}
	for _, region := range []string{"", "CN", " cn "} {
		if got := BanLanguage(region); got != "zh" {
			t.Fatalf("BanLanguage(%q)=%q, want zh", region, got)
		}
	}
	permanent := Ban{Active: true}
	if got, want := permanent.Notice("en"), "Account banned\nPermanent ban\nReason: Not provided"; got != want {
		t.Fatalf("Notice(en)=%q, want %q", got, want)
	}
	timed := Ban{Active: true, Until: 1700000000, Reason: "cheating"}
	if got, want := timed.MessageFor("en"), "Ban expires: 2023-11-15 06:13:20 UTC+8\nReason: cheating"; got != want {
		t.Fatalf("MessageFor(en)=%q, want %q", got, want)
	}
	if got, want := timed.Notice("zh"), "账户已封禁\n"+timed.Message(); got != want {
		t.Fatalf("Notice(zh)=%q, want %q", got, want)
	}
}
