package buildinfo

import "testing"

func TestBuildInfoDisplay(t *testing.T) {
	cases := []struct {
		name string
		in   BuildInfo
		want string
	}{
		{"zero", BuildInfo{}, "dev"},
		{"version only", BuildInfo{Version: "v1.2.3"}, "v1.2.3"},
		{"version commit", BuildInfo{Version: "v1.2.3", Commit: "abc123"}, "v1.2.3 (commit abc123)"},
		{"full", BuildInfo{Version: "v1.2.3", Commit: "abc123", Date: "2026-12-28T00:00:00Z"}, "v1.2.3 (commit abc123, built 2026-12-28T00:00:00Z)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.in.Display(); got != tc.want {
				t.Fatalf("Display() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCurrentAndIsZero(t *testing.T) {
	oldV, oldC, oldD := Version, Commit, Date
	t.Cleanup(func() { Version, Commit, Date = oldV, oldC, oldD })
	Version, Commit, Date = "", "", ""
	if !Current().IsZero() {
		t.Fatal("expected zero BuildInfo when vars empty")
	}
	Version, Commit, Date = "v1.0.0", "deadbeef", "2026-12-28"
	got := Current()
	if got.Version != "v1.0.0" || got.Commit != "deadbeef" || got.Date != "2026-12-28" {
		t.Fatalf("Current() = %+v", got)
	}
}
