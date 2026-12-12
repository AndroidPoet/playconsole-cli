package api

import (
	"net/url"
	"strings"
	"testing"
)

func TestRedactURLHidesPurchaseTokens(t *testing.T) {
	cases := []string{
		"https://androidpublisher.googleapis.com/androidpublisher/v3/applications/com.x/purchases/products/gold/tokens/SECRET?alt=json",
		"https://androidpublisher.googleapis.com/androidpublisher/v3/applications/com.x/purchases/products/gold/tokens/SECRET:acknowledge",
		"https://androidpublisher.googleapis.com/androidpublisher/v3/applications/com.x/purchases/subscriptionsv2/tokens/SECRET",
		"https://androidpublisher.googleapis.com/androidpublisher/v3/applications/com.x/purchases/voidedpurchases?token=SECRET&maxResults=5",
	}

	for _, raw := range cases {
		parsed, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("url.Parse(%q): %v", raw, err)
		}

		got := redactURL(parsed)

		if strings.Contains(got, "SECRET") {
			t.Fatalf("token leaked in %q", got)
		}
		if !strings.Contains(got, "REDACTED") {
			t.Fatalf("expected REDACTED marker in %q", got)
		}
		if strings.Contains(raw, ":acknowledge") && !strings.HasSuffix(got, ":acknowledge") {
			t.Fatalf("expected action suffix to survive in %q", got)
		}
	}
}

func TestRedactURLLeavesOtherURLsUntouched(t *testing.T) {
	raw := "https://androidpublisher.googleapis.com/androidpublisher/v3/applications/com.x/edits/42/tracks/production?alt=json"
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}

	if got := redactURL(parsed); got != raw {
		t.Fatalf("redactURL changed %q to %q", raw, got)
	}
}
