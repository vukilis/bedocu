package embeds

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// fixtures is testdata/urls.json, shared with the frontend's tests
// (features/embeds/providers.test.ts).
type fixtures struct {
	Providers []struct {
		ID           string   `json:"id"`
		Label        string   `json:"label"`
		FrameSources []string `json:"frame_sources"`
	} `json:"providers"`
	Matches []struct {
		URL      string `json:"url"`
		Provider string `json:"provider"`
		Src      string `json:"src"`
	} `json:"matches"`
	Refusals []struct {
		Why string `json:"why"`
		URL string `json:"url"`
	} `json:"refusals"`
}

func loadFixtures(t *testing.T) fixtures {
	t.Helper()
	data, err := os.ReadFile("testdata/urls.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixtures
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Matches) < 30 || len(f.Refusals) < 30 {
		t.Fatalf("fixtures: %d matches, %d refusals", len(f.Matches), len(f.Refusals))
	}
	return f
}

func TestProviders(t *testing.T) {
	f := loadFixtures(t)
	if len(f.Providers) != len(All()) {
		t.Fatalf("%d providers in the fixtures, %d in the registry", len(f.Providers), len(All()))
	}
	for i, p := range All() {
		want := f.Providers[i]
		if p.ID != want.ID || p.Label != want.Label || !slices.Equal(p.FrameSources, want.FrameSources) {
			t.Errorf("provider %d = %q %q %v, want %+v", i, p.ID, p.Label, p.FrameSources, want)
		}
		if got, ok := Get(p.ID); !ok || got.ID != p.ID {
			t.Errorf("Get(%q) = %q, %v", p.ID, got.ID, ok)
		}
	}
	if _, ok := Get("nope"); ok {
		t.Error("Get(nope) found a provider")
	}
}

func TestMatch(t *testing.T) {
	f := loadFixtures(t)
	safe := regexp.MustCompile(`^https://[a-z.-]+/[A-Za-z0-9/_?&=.:,%~!*'()+#-]*$`)
	seen := map[string]bool{}
	for _, tc := range f.Matches {
		id, src, ok := Match(tc.URL)
		if !ok || id != tc.Provider || src != tc.Src {
			t.Errorf("Match(%q) = %q, %q, %v\n want %q, %q", tc.URL, id, src, ok, tc.Provider, tc.Src)
			continue
		}
		seen[id] = true
		p, _ := Get(id)
		if !slices.ContainsFunc(p.FrameSources, func(s string) bool { return strings.HasPrefix(src, strings.TrimSuffix(s, "/")+"/") }) {
			t.Errorf("%q is outside the frame sources %v", src, p.FrameSources)
		}
		if !safe.MatchString(src) {
			t.Errorf("unsafe character in %q", src)
		}
	}
	for _, id := range IDs() {
		if !seen[id] {
			t.Errorf("no fixture matches %s", id)
		}
	}
	for _, tc := range f.Refusals {
		if id, src, ok := Match(tc.URL); ok || id != "" || src != "" {
			t.Errorf("%s: Match(%q) = %q, %q, want a refusal", tc.Why, tc.URL, id, src)
		}
	}
	if _, _, ok := Match("https://viewer.diagrams.net/#R" + strings.Repeat("a", maxAddress)); ok {
		t.Error("an address over the size limit matched")
	}
}

func TestFrameSrc(t *testing.T) {
	for _, tc := range []struct {
		enabled []string
		want    string
	}{
		{nil, "'none'"},
		{[]string{"nope"}, "'none'"},
		{[]string{Vimeo}, "https://player.vimeo.com"},
		// Registry order, whatever the order of the ids.
		{[]string{Figma, YouTube}, "https://www.youtube-nocookie.com https://embed.figma.com https://www.figma.com"},
		{[]string{GoogleSheets}, "https://docs.google.com/spreadsheets/"},
	} {
		if got := FrameSrc(tc.enabled); got != tc.want {
			t.Errorf("FrameSrc(%v) = %q, want %q", tc.enabled, got, tc.want)
		}
	}
	for _, off := range All() {
		on := slices.DeleteFunc(IDs(), func(id string) bool { return id == off.ID })
		got := strings.Fields(FrameSrc(on))
		for _, s := range off.FrameSources {
			if slices.Contains(got, s) {
				t.Errorf("%s is off, but frame-src has %s", off.ID, s)
			}
		}
	}
}
