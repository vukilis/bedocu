package users

import "testing"

func TestUsernameFromEmail(t *testing.T) {
	for email, want := range map[string]string{
		"jane.doe@example.com":                          "jane.doe",
		"Jane+docs@example.com":                         "Jane",
		"a@example.com":                                 "user",
		"x!y#z@example.com":                             "xyz",
		".dots.@example.com":                            "dots",
		"ana.petrović@example.com":                      "ana.petrović",
		"averyveryveryveryveryverylongname@example.com": "averyveryveryveryveryverylon", // 28 = 32 - room for "-NNN"
	} {
		got := UsernameFromEmail(email)
		if got != want {
			t.Errorf("UsernameFromEmail(%q) = %q, want %q", email, got, want)
		}
		if err := ValidateUsername(got); err != nil {
			t.Errorf("%q: %v", got, err)
		}
	}
}
