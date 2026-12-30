package patch

import "testing"

func TestLoadHistory(t *testing.T) {
	for _, gameID := range []string{"ck3", "vic3", "eu5"} {
		history, err := LoadHistory(gameID)
		if err != nil {
			t.Fatalf("LoadHistory(%q) error: %v", gameID, err)
		}

		if len(history) == 0 {
			t.Errorf("LoadHistory(%q) returned 0 patches, want > 0", gameID)
		}
	}
}

func TestMatchVersion(t *testing.T) {
	tests := []struct {
		supported   string
		version     string
		wantMatches bool
		wantJudged  bool
	}{
		{supported: "1.15.*", version: "1.15.3", wantMatches: true, wantJudged: true},
		{supported: "1.14.*", version: "1.15.0", wantMatches: false, wantJudged: true},
		{supported: "1.13*", version: "1.13.2", wantMatches: false, wantJudged: false},
		{supported: "", version: "1.15.0", wantMatches: false, wantJudged: false},
	}

	for _, test := range tests {
		gotMatches, gotJudged := MatchVersion(test.supported, test.version)
		if gotMatches != test.wantMatches || gotJudged != test.wantJudged {
			t.Errorf("MatchVersion(%q, %q) = (%v, %v), want (%v, %v)",
				test.supported, test.version, gotMatches, gotJudged, test.wantMatches, test.wantJudged)
		}
	}
}

func TestPatches_ResolveStartAndListRange(t *testing.T) {
	patches := Merge(
		[]Patch{
			{Version: "1.13.0", Base: "1.12.5"},
			{Version: "1.14.0", Base: "1.13.0"},
			{Version: "1.15.0", Base: "1.14.0"},
		},
		nil,
		nil,
	)

	start, judged := patches.ResolveStart("1.13.*", "", "1.15.0")
	if !judged || start != "1.13.0" {
		t.Fatalf("ResolveStart(1.13.*, 1.15.0) = (%q, %v), want (\"1.13.0\", true)", start, judged)
	}

	inRange := patches.ListRange(start, "1.15.0")
	if len(inRange) != 2 || inRange[0].Version != "1.14.0" || inRange[1].Version != "1.15.0" {
		t.Errorf("ListRange(1.13.0, 1.15.0) = %+v, want [1.14.0, 1.15.0]", inRange)
	}
}
