package install

import (
	"encoding/json"
	"testing"
)

func TestVersion_Compare(t *testing.T) {
	tests := []struct {
		version string
		other   string
		want    int
	}{
		{version: "1.20.1.2", other: "1.20.1", want: 1},
		{version: "1.20.2", other: "1.20.10", want: -1},
		{version: "1.20", other: "1.20.0", want: 0},
		{version: "01.002", other: "1.2", want: 0},
		{version: "1.14.4-openbeta", other: "1.14.3", want: 1},
		{version: "1.14.4-openbeta", other: "1.14.4", want: -1},
		{version: "1.13.2-openbeta", other: "1.13.2-openbeta", want: 0},
		{version: "1.15.X", other: "1.15.0", want: -1},
		{version: "1.19.X", other: "1.19.Y", want: -1},
		{version: "1.+2", other: "1.1", want: -1},
		{version: "1.X", other: "1.X-openbeta", want: 1},
		{version: "", other: "X", want: -1},
		{version: "", other: "", want: 0},
	}

	for _, test := range tests {
		got := ParseVersion(test.version).Compare(ParseVersion(test.other))
		if got != test.want {
			t.Errorf("ParseVersion(%q).Compare(%q) = %d, want %d", test.version, test.other, got, test.want)
		}
	}
}

func TestVersion_CompareZero(t *testing.T) {
	tests := []string{"1", "X"}

	for _, text := range tests {
		version := ParseVersion(text)
		if got, want := (Version{}).Compare(version), ParseVersion("").Compare(version); got != want {
			t.Errorf("Version{}.Compare(%q) = %d, want %d, as the empty text", text, got, want)
		}
	}
}

func TestVersion_FirstTwoNumbers(t *testing.T) {
	tests := []struct {
		version string
		want    string
	}{
		{version: "1.15.1", want: "1.15"},
		{version: "01.24", want: "01.24"},
		{version: "1.25.X", want: "1.25"},
		{version: "1.14-openbeta", want: "1.14"},
		{version: "1.13*", want: "1.13"},
		{version: "1.X*", want: ""},
		{version: "1", want: ""},
		{version: "+1.2", want: ""},
	}

	for _, test := range tests {
		if got := ParseVersion(test.version).FirstTwoNumbers(); got != test.want {
			t.Errorf("ParseVersion(%q).FirstTwoNumbers() = %q, want %q", test.version, got, test.want)
		}
	}
}

func TestVersion_ToDescriptorVersion(t *testing.T) {
	tests := []struct {
		version string
		want    string
	}{
		{version: "1.15.1", want: "1.15.*"},
		{version: "1.14.4-openbeta", want: "1.14.*"},
		{version: "1", want: ""},
		{version: "", want: ""},
	}

	for _, test := range tests {
		if got := ParseVersion(test.version).ToDescriptorVersion().String(); got != test.want {
			t.Errorf("ParseVersion(%q).ToDescriptorVersion() = %q, want %q", test.version, got, test.want)
		}
	}
}

func TestVersion_IsHotfix(t *testing.T) {
	tests := []struct {
		version string
		want    bool
	}{
		{version: "1.16.1", want: true},
		{version: "1.16.0.2", want: true},
		{version: "1.16.X", want: true},
		{version: "1.16.0", want: false},
		{version: "1.16", want: false},
		{version: "X.16.1", want: false},
	}

	for _, test := range tests {
		if got := ParseVersion(test.version).IsHotfix(); got != test.want {
			t.Errorf("ParseVersion(%q).IsHotfix() = %v, want %v", test.version, got, test.want)
		}
	}
}

func TestVersion_IsBeta(t *testing.T) {
	tests := []struct {
		version string
		want    bool
	}{
		{version: "1.12.4-openbeta", want: true},
		{version: "1.12.4", want: false},
		{version: "1.12.4-openbeta.1", want: false},
	}

	for _, test := range tests {
		if got := ParseVersion(test.version).IsBeta(); got != test.want {
			t.Errorf("ParseVersion(%q).IsBeta() = %v, want %v", test.version, got, test.want)
		}
	}
}

func TestVersion_IsInstalled(t *testing.T) {
	tests := []struct {
		version        string
		installVersion string
		want           bool
	}{
		{version: "1.10.2", installVersion: "1.10.2", want: true},
		{version: "1.10.3-openbeta", installVersion: "1.10.3", want: true},
		{version: "1.10.4-openbeta", installVersion: "1.10", want: false},
		{version: "1.10.5", installVersion: "1.10.5-openbeta", want: false},
		{version: "1.22", installVersion: "1.22.0", want: false},
	}

	for _, test := range tests {
		got := ParseVersion(test.version).IsInstalled(ParseVersion(test.installVersion))
		if got != test.want {
			t.Errorf("ParseVersion(%q).IsInstalled(%q) = %v, want %v", test.version, test.installVersion, got, test.want)
		}
	}
}

func TestVersion_Match(t *testing.T) {
	tests := []struct {
		supported   string
		version     string
		wantMatches bool
		wantJudged  bool
	}{
		{supported: "1.20.*", version: "1.20.1.2", wantMatches: true, wantJudged: true},
		{supported: "1.20.*", version: "1.21.0", wantMatches: false, wantJudged: true},
		{supported: "1.27.1", version: "1.27.1", wantMatches: true, wantJudged: true},
		{supported: "1.23", version: "1.23.0", wantMatches: false, wantJudged: true},
		{supported: "01.28", version: "1.28", wantMatches: true, wantJudged: true},
		{supported: "1.13*", version: "1.13.2", wantMatches: true, wantJudged: true},
		{supported: "1.13*", version: "1.14.0", wantMatches: false, wantJudged: true},
		{supported: "1.29.X", version: "1.29.X", wantMatches: true, wantJudged: false},
		{supported: "1.+2", version: "1.2", wantMatches: false, wantJudged: false},
		{supported: "1.30.*", version: "build 5512", wantMatches: false, wantJudged: false},
		{supported: "1.31.*", version: "1.31.4-openbeta", wantMatches: true, wantJudged: false},
		{supported: "1.33.1-openbeta", version: "1.33.1-openbeta", wantMatches: true, wantJudged: false},
		{supported: "1.34.1-openbeta", version: "1.34.1", wantMatches: false, wantJudged: false},
		{supported: "", version: "", wantMatches: true, wantJudged: false},
	}

	for _, test := range tests {
		matches, judged := ParseVersion(test.supported).Match(ParseVersion(test.version))
		if matches != test.wantMatches || judged != test.wantJudged {
			t.Errorf("ParseVersion(%q).Match(%q) = %v, %v, want %v, %v",
				test.supported, test.version, matches, judged, test.wantMatches, test.wantJudged)
		}
	}
}

func TestVersion_MarshalText(t *testing.T) {
	type install struct {
		Version Version `json:"version"`
	}

	content, err := json.Marshal(install{Version: ParseVersion("1.11.4-openbeta")})
	if err != nil {
		t.Fatalf("json.Marshal returned an error: %v", err)
	}

	if got, want := string(content), `{"version":"1.11.4-openbeta"}`; got != want {
		t.Errorf("json.Marshal = %s, want %s", got, want)
	}

	var got install
	if err := json.Unmarshal(content, &got); err != nil {
		t.Fatalf("json.Unmarshal(%s) returned an error: %v", content, err)
	}

	if !got.Version.IsBeta() || got.Version.Compare(ParseVersion("1.11.4")) != -1 {
		t.Errorf("json.Unmarshal(%s) = %q, want an open beta read into its parts", content, got.Version)
	}
}
