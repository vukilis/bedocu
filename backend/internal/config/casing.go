package config

import (
	"bytes"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// foldName reduces a name to lower-case ASCII without '_' and '-', so
// max_upload_mb, maxUploadMb, MaxUploadMB, max-upload-mb and MAX_UPLOAD_MB
// all compare equal. Spellings are matched against the known names, not
// converted, so acronyms need no word-splitting rules (geoIPDb = GEOIP_DB).
func foldName(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '_' || c == '-':
		case c >= 'A' && c <= 'Z':
			b.WriteByte(c + ('a' - 'A'))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// EnvLookup returns a LookupFunc over environ ("KEY=value" pairs, as from
// os.Environ) that also finds the BEDOCU_* variables Load reads when they
// are spelled in another case: bedocuMaxUploadMb, BedocuMaxUploadMB or
// bedocu-max-upload-mb all stand for BEDOCU_MAX_UPLOAD_MB. The exact name
// wins over another spelling; among other spellings, the first in environ.
// Unknown names are ignored, except BEDOCU_SSO_<K>_* (per-provider
// variables), which are passed through under their exact name.
func EnvLookup(environ []string) LookupFunc {
	known := make(map[string]string, len(envVars)+1) // folded → canonical
	known[foldName(envConfigPath)] = envConfigPath
	known[foldName(EnvSSOProviders)] = EnvSSOProviders
	for _, ev := range envVars {
		known[foldName(ev.name)] = ev.name
	}
	vals := make(map[string]string)
	exact := make(map[string]bool)
	for _, kv := range environ {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		canon, ok := known[foldName(k)]
		if !ok {
			// BEDOCU_SSO_<K>_* names are dynamic: exact spelling only.
			if strings.HasPrefix(k, envSSOPrefix) {
				vals[k], exact[k] = v, true
			}
			continue
		}
		if k == canon {
			vals[canon], exact[canon] = v, true
		} else if _, seen := vals[canon]; !seen {
			vals[canon] = v
		}
	}
	return func(key string) (string, bool) {
		v, ok := vals[key]
		return v, ok
	}
}

// normalizeYAMLKeys rewrites mapping keys of a config file that name a known
// field of cfg in another case (maxUploadMb, MaxUploadMB, max-upload-mb) to
// the field's snake_case yaml tag. Only keys of structs are rewritten; keys
// that match no field are left for the strict decoder to report. The edits
// are made in the source text, so decode errors keep their line numbers.
// When nothing needs a change, data itself is returned.
func normalizeYAMLKeys(data []byte, cfg any) []byte {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil || len(root.Content) == 0 {
		return data // the strict decoder reports the error
	}
	var edits []keyEdit
	collectKeyEdits(root.Content[0], reflect.TypeOf(cfg).Elem(), &edits)
	if len(edits) == 0 {
		return data
	}
	return applyKeyEdits(data, edits)
}

// keyEdit replaces the key scalar at line/column (1-based, as yaml.v3
// reports them) with name.
type keyEdit struct {
	line, col int
	old, name string
	style     yaml.Style
}

func collectKeyEdits(n *yaml.Node, t reflect.Type, edits *[]keyEdit) {
	if n.Kind != yaml.MappingNode || t.Kind() != reflect.Struct {
		return
	}
	fields := yamlFields(t)
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Kind != yaml.ScalarNode {
			continue
		}
		f, ok := fields[foldName(k.Value)]
		if !ok {
			continue
		}
		if k.Value != f.name {
			*edits = append(*edits, keyEdit{line: k.Line, col: k.Column, old: k.Value, name: f.name, style: k.Style})
		}
		collectKeyEdits(v, f.typ, edits)
	}
}

type yamlField struct {
	name string
	typ  reflect.Type
}

// yamlFields maps the folded yaml tag of every decodable field of struct t.
func yamlFields(t reflect.Type) map[string]yamlField {
	out := make(map[string]yamlField, t.NumField())
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if name == "" || name == "-" || !f.IsExported() {
			continue
		}
		out[foldName(name)] = yamlField{name: name, typ: f.Type}
	}
	return out
}

// applyKeyEdits applies edits to data. An edit whose source text is not the
// expected plain or quoted key is skipped (the decoder then reports the key).
func applyKeyEdits(data []byte, edits []keyEdit) []byte {
	// Apply from the end so earlier offsets stay valid.
	slices.SortFunc(edits, func(a, b keyEdit) int {
		if a.line != b.line {
			return b.line - a.line
		}
		return b.col - a.col
	})
	out := slices.Clone(data)
	for _, e := range edits {
		off, ok := offsetOf(out, e.line, e.col)
		if !ok {
			continue
		}
		token := e.old
		switch e.style {
		case yaml.DoubleQuotedStyle:
			token = `"` + e.old + `"`
		case yaml.SingleQuotedStyle:
			token = `'` + e.old + `'`
		case 0:
		default:
			continue
		}
		if !bytes.HasPrefix(out[off:], []byte(token)) {
			continue
		}
		out = slices.Replace(out, off, off+len(token), []byte(e.name)...)
	}
	return out
}

// offsetOf converts a 1-based line and rune column to a byte offset.
func offsetOf(data []byte, line, col int) (int, bool) {
	off := 0
	for l := 1; l < line; l++ {
		i := bytes.IndexByte(data[off:], '\n')
		if i < 0 {
			return 0, false
		}
		off += i + 1
	}
	for c := 1; c < col; c++ {
		if off >= len(data) || data[off] == '\n' {
			return 0, false
		}
		_, size := utf8.DecodeRune(data[off:])
		off += size
	}
	return off, true
}
