package notes

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxSlugLen is the longest slug Slugify produces (bytes; slugs are ASCII).
// It keeps "<slug>-NN.md" well below common file name limits (255 bytes).
const MaxSlugLen = 80

// translit maps lower-case non-ASCII letters to ASCII. Serbian Latin and
// Cyrillic come first (the main audience); the rest covers common Latin
// diacritics. Anything not listed becomes a separator.
var translit = map[rune]string{
	// Serbian Latin
	'č': "c", 'ć': "c", 'š': "s", 'ž': "z", 'đ': "dj",
	// Serbian Cyrillic
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'ђ': "dj", 'е': "e", 'ж': "z",
	'з': "z", 'и': "i", 'ј': "j", 'к': "k", 'л': "l", 'љ': "lj", 'м': "m", 'н': "n",
	'њ': "nj", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'ћ': "c", 'у': "u",
	'ф': "f", 'х': "h", 'ц': "c", 'ч': "c", 'џ': "dz", 'ш': "s",
	// Other Latin diacritics
	'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'ä': "a", 'å': "a", 'ā': "a", 'ą': "a", 'æ': "ae",
	'ç': "c", 'ď': "d", 'è': "e", 'é': "e", 'ê': "e", 'ë': "e", 'ē': "e", 'ę': "e", 'ě': "e",
	'ì': "i", 'í': "i", 'î': "i", 'ï': "i", 'ī': "i", 'ł': "l", 'ľ': "l", 'ĺ': "l",
	'ñ': "n", 'ń': "n", 'ň': "n", 'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ö': "o", 'ø': "o",
	'ő': "o", 'ō': "o", 'œ': "oe", 'ŕ': "r", 'ř': "r", 'ś': "s", 'ș': "s", 'ş': "s", 'ß': "ss",
	'ť': "t", 'ț': "t", 'ţ': "t", 'ù': "u", 'ú': "u", 'û': "u", 'ü': "u", 'ū': "u", 'ů': "u",
	'ű': "u", 'ý': "y", 'ÿ': "y", 'ź': "z", 'ż': "z",
}

// Slugify turns s into a file-system-safe name made of [a-z0-9-]: lower-cased,
// Serbian (Latin and Cyrillic) and common Latin diacritics transliterated,
// every other run of characters collapsed into one dash, no leading or
// trailing dash, at most MaxSlugLen bytes. If nothing is left, it returns
// fallback (which must itself be a valid slug).
func Slugify(s, fallback string) string {
	var b strings.Builder
	b.Grow(min(len(s), MaxSlugLen))
	dash := false // a separator is pending
	for _, r := range strings.ToLower(s) {
		var piece string
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			piece = string(r)
		default:
			piece = translit[r]
		}
		if piece == "" {
			dash = true
			continue
		}
		if dash && b.Len() > 0 {
			if b.Len()+1+len(piece) > MaxSlugLen {
				break
			}
			b.WriteByte('-')
		}
		dash = false
		if b.Len()+len(piece) > MaxSlugLen {
			break
		}
		b.WriteString(piece)
	}
	if b.Len() == 0 {
		return fallback
	}
	return b.String()
}

// ValidSlug reports whether s is a slug Slugify could have produced (plus a
// numeric suffix): non-empty, at most MaxSlugLen+8 bytes, [a-z0-9] runs
// joined by single dashes. Reserved names (.archive, _attachments) and
// anything with a dot, slash, NUL or upper-case letter fail.
func ValidSlug(s string) bool {
	if s == "" || len(s) > MaxSlugLen+8 || !utf8.ValidString(s) {
		return false
	}
	prevDash := true // disallow a leading dash
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			prevDash = false
		case c == '-':
			if prevDash {
				return false
			}
			prevDash = true
		default:
			return false
		}
	}
	return !prevDash
}

// withSuffix returns slug for n <= 1 and "<slug>-<n>" otherwise, trimming
// slug so the result stays within MaxSlugLen+8 bytes.
func withSuffix(slug string, n int) string {
	if n <= 1 {
		return slug
	}
	suffix := "-" + strconv.Itoa(n)
	if len(slug)+len(suffix) > MaxSlugLen+8 {
		slug = strings.TrimRight(slug[:MaxSlugLen+8-len(suffix)], "-")
	}
	return slug + suffix
}
