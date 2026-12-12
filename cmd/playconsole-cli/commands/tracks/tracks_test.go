package tracks

import (
	"testing"

	"google.golang.org/api/androidpublisher/v3"
)

func TestReleaseToPromotePicksHighestVersionCode(t *testing.T) {
	releases := []*androidpublisher.TrackRelease{
		{Name: "old", VersionCodes: []int64{10}},
		{Name: "new", VersionCodes: []int64{12, 11}},
	}

	got := releaseToPromote(releases, 0)

	if got == nil || got.Name != "new" {
		t.Fatalf("expected release 'new', got %+v", got)
	}
}

func TestReleaseToPromoteFindsRequestedVersionCode(t *testing.T) {
	releases := []*androidpublisher.TrackRelease{
		{Name: "new", VersionCodes: []int64{12}},
		{Name: "old", VersionCodes: []int64{10}},
	}

	got := releaseToPromote(releases, 10)

	if got == nil || got.Name != "old" {
		t.Fatalf("expected release 'old', got %+v", got)
	}
}

func TestReleaseToPromoteReturnsNilWhenVersionCodeIsAbsent(t *testing.T) {
	releases := []*androidpublisher.TrackRelease{{Name: "new", VersionCodes: []int64{12}}}

	if got := releaseToPromote(releases, 99); got != nil {
		t.Fatalf("expected nil, got %+v", got)
	}
	if got := releaseToPromote(nil, 0); got != nil {
		t.Fatalf("expected nil for no releases, got %+v", got)
	}
}
