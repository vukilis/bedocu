package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
	"github.com/vukilis/bedocu/internal/prefs"
	"github.com/vukilis/bedocu/internal/rbac"
)

// JSON schemas (OpenAPI 3.1 = JSON Schema 2020-12) from Go types, following
// their json tags. Extra struct tags describe a field to API clients:
//
//	doc:"text"        what the field means ("null = never")
//	enum:"a,b"        its values; "$name" names one of enumSets
//	api:"required"    the field must be sent (request types only)
//	api:"nullable"    null has a meaning of its own (request types only)
//
// In an answer every field without omitempty is always there and a pointer
// may be null (with omitempty it is left out instead). In a request a field
// is optional unless marked required, and a pointer only tells absent from
// zero, so it is not shown as nullable.
// An int64 named at, since or *_at is a unix time in milliseconds.
// Types of other packages are described in typeDocs instead of tags.

// object is a JSON object that keeps the order of its members, so fields
// show up in the order of the Go struct.
type object []member

type member struct {
	key   string
	value any
}

// MarshalJSON implements json.Marshaler.
func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := marshalPlain(m.key)
		if err != nil {
			return nil, err
		}
		v, err := marshalPlain(m.value)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// marshalPlain is json.Marshal without HTML escaping (<, >, & stay readable).
func marshalPlain(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// enumSets are the named value sets of enum tags, taken from where the
// values are defined.
var enumSets = map[string][]string{
	"doctype":     config.NoteTypes,
	"access":      stringsOf([]rbac.Level{rbac.LevelView, rbac.LevelRead, rbac.LevelWrite, rbac.LevelManage}),
	"role_access": stringsOf([]rbac.Level{rbac.LevelView, rbac.LevelRead, rbac.LevelWrite}),
	"log_level":   stringsOf(audit.Levels),
	"log_area":    stringsOf(audit.Categories),
	"color":       slices.Sorted(maps.Keys(validColors)),
}

func stringsOf[T ~string](in []T) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = string(v)
	}
	return out
}

// fieldDoc describes a field: its doc, enum and api tags.
type fieldDoc struct {
	Text     string
	Enum     []string
	Required bool
	Nullable bool
}

// typeDocs describes the fields (by JSON name) of types outside this
// package and of ClientConfig, which have no doc tags.
var typeDocs = map[reflect.Type]map[string]fieldDoc{
	reflect.TypeFor[prefs.Preferences](): prefsDocs,
	reflect.TypeFor[prefs.Patch]():       prefsDocs,
	reflect.TypeFor[gen.Collection](): {
		"slug":     {Text: "Name of its directory and part of the paths of its documents"},
		"icon":     {Text: "Icon name, empty = the default"},
		"color":    {Text: "Empty = the default", Enum: enumSets["color"]},
		"position": {Text: "Sort order inside the project, then by name"},
	},
	reflect.TypeFor[notes.SnippetPart](): {
		"match": {Text: "This part is a search hit"},
	},
	reflect.TypeFor[ClientConfig](): {
		"base_url":               {Text: "Public address of this instance, without a trailing slash"},
		"public_sharing":         {Text: "Documents can get public links"},
		"max_upload_mb":          {Text: "Largest attachment"},
		"allowed_upload_types":   {Text: "Media types an attachment may have"},
		"max_document_mb":        {Text: "Largest document"},
		"autosave_debounce_ms":   {Text: "How long the editor waits before it autosaves"},
		"max_avatar_kb":          {Text: "Largest avatar upload"},
		"max_emoji_kb":           {Text: "Largest custom emoji upload"},
		"max_logo_kb":            {Text: "Largest personal logo upload"},
		"max_import_mb":          {Text: "Largest backup that can be imported"},
		"embeds":                 {Text: "Sites whose addresses are shown embedded, e.g. youtube"},
		"archive_retention_days": {Text: "Archived documents are deleted for good after this many days; 0 = never"},
	},
}

// prefsDocs describes the preferences, alike in answers and in a PATCH.
var prefsDocs = map[string]fieldDoc{
	"theme":                {Enum: config.Themes},
	"date_format":          {Enum: config.DateFormats},
	"time_format":          {Enum: config.TimeFormats},
	"first_day_of_week":    {Enum: config.FirstDays},
	"autosave":             {Text: "The editor saves while you type"},
	"note_text_size":       {Text: "Text size of rendered documents, " + strconv.Itoa(config.MinNoteTextPx) + " to " + strconv.Itoa(config.MaxNoteTextPx) + " px"},
	"syntax_theme":         {Text: "Colours of code blocks and the editor", Enum: config.SyntaxThemes},
	"viewer_insights":      {Text: "Your views are counted, and you see who read your documents"},
	"silent_notifications": {Text: "Do not disturb: notifications arrive without a badge"},
	"toc_position":         {Text: "Where the table of contents shows", Enum: config.TocPositions},
	"pinned_tabs":          {Text: "What pinned tabs show", Enum: config.PinnedTabModes},
	"show_tabs":            {Text: "Open documents are tabs"},
	"tabs_mode":            {Text: "Size of the tabs", Enum: config.TabsModes},
	"note_width":           {Text: "Width of the read view", Enum: config.NoteWidths},
	"note_font":            {Text: "Font of rendered documents", Enum: config.NoteFonts},
	"editor_text_size":     {Text: "Text size of the editor in px, 0 = the same as `note_text_size`"},
	"editor_line_numbers":  {Text: "The editor shows line numbers"},
	"editor_word_wrap":     {Text: "The editor wraps long lines"},
	"new_note_type":        {Text: "Type a new document starts with", Enum: config.NoteTypes},
	"sidebar_calendar":     {Text: "The sidebar shows the calendar"},
	"sidebar_templates":    {Text: "The sidebar shows the templates"},
	"sidebar_density":      {Text: "Height of the sidebar's rows", Enum: config.SidebarDensities},
	"embeds_autoload":      {Text: "Embeds load as you scroll to them, without a click"},
	"shortcuts":            {Text: "Your own keyboard shortcuts (action → keys, empty = off); a change replaces the whole map"},
	"color_theme":          {Text: "Colour theme: " + strings.Join(config.ColorThemes, ", ") + ". Send an empty string to go back to the default"},
	"accent_color":         {Text: "`#rrggbb` in lower case, empty = the theme's own"},
	"accent_text_color":    {Text: "`#rrggbb` in lower case, empty = the theme's own"},
	"start_view":           {Text: "What the start page opens: `home`, `last`, `search`, `recent`, `project:<id>` or `document:<id>`. Send an empty string to go back to the default"},
	"notify_mention":       {Text: "Notifications about mentions", Enum: config.NotifyModes},
	"notify_change":        {Text: "Notifications about documents you follow", Enum: config.NotifyModes},
	"brand_name":           {Text: "Your own name for the app. Send an empty string to go back to the default"},
	"brand_description":    {Text: "Your own description of the app. Send an empty string to go back to the default"},
	"brand_logo_url":       {Text: "Your own logo, null = the built-in one"},
}

// schemaNames overrides component names that say too little on their own.
var schemaNames = map[reflect.Type]string{
	reflect.TypeFor[prefs.Patch](): "PreferencesPatch",
	// The body of PATCH /projects/{id} as well.
	reflect.TypeFor[UpdateCollectionRequest](): "NameAndAppearancePatch",
}

// schemaSet builds the component schemas of the types it is asked for.
type schemaSet struct {
	names    map[reflect.Type]string
	taken    map[string]reflect.Type
	done     map[string]object // by component name; nil while being built
	problems []string
}

func newSchemaSet() *schemaSet {
	return &schemaSet{names: map[reflect.Type]string{}, taken: map[string]reflect.Type{}, done: map[string]object{}}
}

// components lists the schemas built so far by name.
func (s *schemaSet) components() object {
	names := make([]string, 0, len(s.done))
	for n := range s.done {
		names = append(names, n)
	}
	slices.Sort(names)
	out := make(object, len(names))
	for i, n := range names {
		out[i] = member{n, s.done[n]}
	}
	return out
}

func (s *schemaSet) problem(format string, args ...any) {
	if p := fmt.Sprintf(format, args...); !slices.Contains(s.problems, p) {
		s.problems = append(s.problems, p)
	}
}

// body is the schema of a JSON body of v's type.
func (s *schemaSet) body(v any, request bool) object {
	return s.schema(reflect.TypeOf(v), request)
}

// schema is t's schema; a named struct becomes a component and a $ref to it.
func (s *schemaSet) schema(t reflect.Type, request bool) object {
	switch t {
	case reflect.TypeFor[time.Time]():
		return object{{"type", "string"}, {"format", "date-time"}}
	case reflect.TypeFor[optionalID]():
		return object{{"type", []string{"integer", "null"}}, {"format", "int64"}}
	case reflect.TypeFor[json.RawMessage]():
		return object{}
	}
	switch t.Kind() {
	case reflect.Pointer:
		elem := s.schema(t.Elem(), request)
		if request {
			return elem
		}
		return nullable(elem)
	case reflect.Interface:
		return object{}
	case reflect.String:
		return object{{"type", "string"}}
	case reflect.Bool:
		return object{{"type", "boolean"}}
	case reflect.Int64, reflect.Uint64:
		return object{{"type", "integer"}, {"format", "int64"}}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32:
		return object{{"type", "integer"}}
	case reflect.Float32, reflect.Float64:
		return object{{"type", "number"}}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return object{{"type", "string"}, {"contentEncoding", "base64"}}
		}
		return object{{"type", "array"}, {"items", s.schema(t.Elem(), request)}}
	case reflect.Map:
		return object{{"type", "object"}, {"additionalProperties", s.schema(t.Elem(), request)}}
	case reflect.Struct:
		if t.Name() == "" {
			return s.structSchema(t, request)
		}
		name := s.name(t, request)
		if _, ok := s.done[name]; !ok {
			s.done[name] = nil // breaks the cycle of a recursive type
			s.done[name] = s.structSchema(t, request)
		}
		return object{{"$ref", "#/components/schemas/" + name}}
	}
	s.problem("%s: no JSON schema for kind %s", t, t.Kind())
	return object{}
}

// name is t's component name: its Go name, a generic Page[Thing] as
// ThingPage. Another package's type whose name is taken gets the package in
// front, a type used in requests and answers alike "Input" at the end.
func (s *schemaSet) name(t reflect.Type, request bool) string {
	name, ok := s.names[t]
	if !ok {
		name = schemaNames[t]
		if name == "" {
			name = t.Name()
			if outer, arg, generic := strings.Cut(name, "["); generic {
				name = path.Ext("x" + strings.TrimSuffix(arg, "]"))[1:] + outer
			}
		}
		if _, clash := s.taken[name]; clash {
			name = capitalize(path.Base(t.PkgPath())) + name
		}
		for n, base := 2, name; ; n++ {
			if _, clash := s.taken[name]; !clash {
				break
			}
			name = base + strconv.Itoa(n)
		}
		s.names[t], s.taken[name] = name, t
	}
	if request && !strings.HasSuffix(name, "Request") && !strings.HasSuffix(name, "Patch") {
		return name + "Input"
	}
	return name
}

func capitalize(s string) string {
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// schemaField is one JSON field of a struct with the type that declares it.
type schemaField struct {
	name      string
	omitempty bool
	field     reflect.StructField
	owner     reflect.Type
	depth     int
}

// jsonFields lists t's JSON fields like encoding/json sees them: embedded
// structs are flattened, a shallower field hides a deeper one of its name.
func jsonFields(t reflect.Type, depth int) []schemaField {
	var out []schemaField
	add := func(f schemaField) {
		i := slices.IndexFunc(out, func(o schemaField) bool { return o.name == f.name })
		switch {
		case i < 0:
			out = append(out, f)
		case f.depth < out[i].depth:
			out[i] = f
		}
	}
	for i := range t.NumField() {
		f := t.Field(i)
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if f.Anonymous && name == "" {
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				for _, inner := range jsonFields(ft, depth+1) {
					add(inner)
				}
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		add(schemaField{name: name, omitempty: hasOption(opts, "omitempty") || hasOption(opts, "omitzero"), field: f, owner: t, depth: depth})
	}
	return out
}

func hasOption(list, option string) bool { return slices.Contains(strings.Split(list, ","), option) }

func (s *schemaSet) structSchema(t reflect.Type, request bool) object {
	props, required := object{}, []string{}
	for _, f := range jsonFields(t, 0) {
		d := s.fieldDoc(f)
		typ := f.field.Type
		if f.omitempty && typ.Kind() == reflect.Pointer {
			typ = typ.Elem() // left out instead of null
		}
		schema := s.schema(typ, request)
		if len(d.Enum) > 0 {
			schema = withEnum(schema, d.Enum)
		}
		if request && d.Nullable && !isNullable(schema) {
			schema = nullable(schema)
		}
		if text := d.Text; isTimestamp(f) || text != "" {
			if isTimestamp(f) {
				text = strings.TrimSuffix("Unix time in milliseconds; "+text, "; ")
			}
			schema = append(slices.Clone(schema), member{"description", text})
		}
		props = append(props, member{f.name, schema})
		if (request && d.Required) || (!request && !f.omitempty) {
			required = append(required, f.name)
		}
	}
	out := object{{"type", "object"}, {"properties", props}}
	if len(required) > 0 {
		out = append(out, member{"required", required})
	}
	return out
}

// isTimestamp: unix milliseconds by the naming convention of the API.
func isTimestamp(f schemaField) bool {
	t := f.field.Type
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.Kind() == reflect.Int64 && (f.name == "at" || f.name == "since" || strings.HasSuffix(f.name, "_at"))
}

// fieldDoc is f's description from typeDocs or its struct tags.
func (s *schemaSet) fieldDoc(f schemaField) fieldDoc {
	if docs, ok := typeDocs[f.owner]; ok {
		return docs[f.name]
	}
	d := fieldDoc{Text: f.field.Tag.Get("doc"), Enum: s.enum(f.field.Tag.Get("enum"))}
	for _, opt := range strings.Split(f.field.Tag.Get("api"), ",") {
		switch opt {
		case "":
		case "required":
			d.Required = true
		case "nullable":
			d.Nullable = true
		default:
			s.problem("%s.%s: unknown api tag option %q", f.owner, f.field.Name, opt)
		}
	}
	return d
}

// enum resolves an enum tag: "a,b" or "$name" (enumSets).
func (s *schemaSet) enum(tag string) []string {
	if tag == "" {
		return nil
	}
	if name, ok := strings.CutPrefix(tag, "$"); ok {
		set, known := enumSets[name]
		if !known {
			s.problem("unknown enum set $%s (add it to enumSets in openapi_schema.go)", name)
		}
		return set
	}
	return strings.Split(tag, ",")
}

func isNullable(schema object) bool {
	for _, m := range schema {
		if types, ok := m.value.([]string); ok && m.key == "type" {
			return slices.Contains(types, "null")
		}
		if m.key == "anyOf" {
			return true
		}
	}
	return false
}

// nullable lets schema also be null.
func nullable(schema object) object {
	if len(schema) == 0 || isNullable(schema) {
		return schema
	}
	if typ, ok := schema[0].value.(string); ok && schema[0].key == "type" {
		out := slices.Clone(schema)
		out[0].value = []string{typ, "null"}
		return out
	}
	return object{{"anyOf", []object{schema, {{"type", "null"}}}}}
}

// withEnum limits schema to values; one that may be null keeps null.
func withEnum(schema object, values []string) object {
	enum := make([]any, 0, len(values)+1)
	for _, v := range values {
		enum = append(enum, v)
	}
	if isNullable(schema) {
		enum = append(enum, nil)
	}
	return append(slices.Clone(schema), member{"enum", enum})
}
