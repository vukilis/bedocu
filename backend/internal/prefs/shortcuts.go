package prefs

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ShortcutActions are the action ids a user may rebind.
// Keep in sync with the shortcut table in the frontend.
var ShortcutActions = []string{
	"save", "search", "toggle_sidebar", "tags", "shortcuts_help", "edit", "rename",
	"tab_next", "tab_prev", "tab_close", "tab_reopen", "tab_pin",
	"bold", "italic", "strike", "code", "link", "codeblock",
	"h1", "h2", "h3", "numbered", "bullet", "task", "quote",
}

// shortcutModifiers are the allowed modifiers, in their required order.
var shortcutModifiers = []string{"Mod", "Alt", "Shift"}

// ValidShortcut reports whether combo is a valid key combination:
// optional modifiers in the order Mod+, Alt+, Shift+ (each at most once),
// then exactly one key: A-Z, 0-9, F1-F12 or one of . , / ; ' [ ] - = \ `.
// The empty string (shortcut disabled) is not a combo; callers allow it.
func ValidShortcut(combo string) bool {
	parts := strings.Split(combo, "+")
	key := parts[len(parts)-1]
	next := 0
	for _, m := range parts[:len(parts)-1] {
		i := slices.Index(shortcutModifiers, m)
		if i < next {
			return false // unknown, repeated or out of order
		}
		next = i + 1
	}
	return validKey(key)
}

func validKey(k string) bool {
	if len(k) == 1 {
		c := k[0]
		return c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte(".,/;'[]-=\\`", c) >= 0
	}
	if len(k) >= 2 && len(k) <= 3 && k[0] == 'F' {
		for n := 1; n <= 12; n++ {
			if k == fmt.Sprintf("F%d", n) {
				return true
			}
		}
	}
	return false
}

func validateShortcuts(m *map[string]string) error {
	if m == nil {
		return nil
	}
	for _, action := range slices.Sorted(maps.Keys(*m)) { // deterministic error
		combo := (*m)[action]
		if !slices.Contains(ShortcutActions, action) {
			return &InvalidError{Field: "shortcuts", Msg: fmt.Sprintf("unknown action %q", action)}
		}
		if combo != "" && !ValidShortcut(combo) {
			return &InvalidError{Field: "shortcuts", Msg: fmt.Sprintf("invalid combo %q for %q", combo, action)}
		}
	}
	return nil
}
