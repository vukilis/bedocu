package httpapi

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/vukilis/bedocu/internal/auth"
	"github.com/vukilis/bedocu/internal/prefs"
)

const openAPIGolden = "testdata/openapi.golden.json"

// undocumentedRoutes are the routes an API key can use that the description
// leaves out on purpose, with the reason.
var undocumentedRoutes = map[string]string{}

// testSpec is the description of every route, as JSON and decoded.
func testSpec(t *testing.T) (raw []byte, spec map[string]any) {
	t.Helper()
	doc, problems := buildOpenAPI(allRoutes(t), "test", "https://docs.example.com")
	for _, p := range problems {
		t.Error(p)
	}
	raw, err := marshalPlain(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	return raw, spec
}

// TestOpenAPIGolden compares the description with
// testdata/openapi.golden.json, so a changed answer shows up in review.
// Regenerate: go test ./internal/httpapi -run TestOpenAPIGolden -update
func TestOpenAPIGolden(t *testing.T) {
	raw, _ := testSpec(t)
	var got bytes.Buffer
	if err := json.Indent(&got, raw, "", "  "); err != nil {
		t.Fatal(err)
	}
	got.WriteByte('\n')
	if *updateGolden {
		if err := os.WriteFile(openAPIGolden, got.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(openAPIGolden)
	if err != nil {
		t.Fatalf("read golden (run with -update): %v", err)
	}
	if !bytes.Equal(got.Bytes(), want) {
		t.Errorf("the API description differs from %s; check the change and run go test ./internal/httpapi -run TestOpenAPIGolden -update\n%s",
			openAPIGolden, lineDiff(string(want), got.String()))
	}
}

// TestOpenAPICoverage: every route an API key can use is documented, and no
// other than the public ones.
func TestOpenAPICoverage(t *testing.T) {
	excepted := map[string]bool{}
	for _, ri := range allRoutes(t) {
		k := ri.Method + " " + ri.Path
		if _, ok := undocumentedRoutes[k]; ok {
			excepted[k] = true
			if ri.Doc != nil || !ri.keyUsable() {
				t.Errorf("%s needs no exception: drop it from undocumentedRoutes", k)
			}
			continue
		}
		switch {
		case ri.Doc == nil && ri.keyUsable():
			t.Errorf("%s has no documentation, but an API key can use it.\n%s", k, howToDocument(ri))
		case ri.Doc != nil && (ri.SessionOnly || ri.Access == Admin):
			t.Errorf("%s (%s) has a doc(...), but the API description leaves out admin and session-only routes: remove it", k, registeredIn(k))
		}
	}
	for k := range undocumentedRoutes {
		if !excepted[k] {
			t.Errorf("undocumentedRoutes has %s, which is not a route", k)
		}
	}
}

// howToDocument tells what to add for an undocumented route.
func howToDocument(ri routeInfo) string {
	k := ri.Method + " " + ri.Path
	example := `doc("List things", returns(ThingList{}))`
	switch ri.Method {
	case http.MethodPost:
		example = `doc("Create a thing", takes(CreateThingRequest{}), creates(ThingResponse{}), fails(CodeThingNameTaken))`
	case http.MethodPut, http.MethodPatch:
		example = `doc("Change a thing", takes(UpdateThingRequest{}), returns(ThingResponse{}), fails(CodeThingNameTaken))`
	case http.MethodDelete:
		example = `doc("Delete a thing", returnsNothing())`
	}
	return fmt.Sprintf(`  In %s, add as the last argument of its registration:
      %s
  with the types the handler really decodes and writes (options: routedoc.go; describe fields with doc:"..." and enum:"..." tags, openapi_schema.go),
  then run: go test ./internal/httpapi -run 'TestOpenAPI' -update
  A route that must never take an API key is registered with sessionOnly() instead; one that is of no use to API clients goes into undocumentedRoutes (openapi_test.go) with the reason.`,
		registeredIn(k), example)
}

// registeredIn finds the source line that registers a route.
func registeredIn(pattern string) string {
	files, _ := filepath.Glob("*.go")
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil || strings.HasSuffix(name, "_test.go") {
			continue
		}
		for i, line := range strings.Split(string(src), "\n") {
			if strings.Contains(line, `"`+pattern+`"`) {
				return name + ":" + strconv.Itoa(i+1)
			}
		}
	}
	return "the file that registers it"
}

// TestOpenAPIOperations checks the generated paths against the registry:
// exactly the documented routes, with their path parameters, scopes and
// errors, and nothing an API key can't use.
func TestOpenAPIOperations(t *testing.T) {
	_, spec := testSpec(t)
	paths := spec["paths"].(map[string]any)
	ids := map[string]string{}
	left := 0
	for _, item := range paths {
		left += len(item.(map[string]any))
	}
	for _, ri := range allRoutes(t) {
		k := ri.Method + " " + ri.Path
		item, _ := paths[ri.Path].(map[string]any)
		op, listed := item[strings.ToLower(ri.Method)].(map[string]any)
		if want := ri.Doc != nil && (ri.keyUsable() || ri.Access == Public); listed != want {
			t.Errorf("%s: in the description = %v, want %v", k, listed, want)
		}
		if !listed {
			continue
		}
		left--

		id := op["operationId"].(string)
		if other, dup := ids[id]; dup {
			t.Errorf("%s and %s share the operationId %s", k, other, id)
		}
		ids[id] = k

		var inPath, inSpec []string
		for _, m := range pathParam.FindAllStringSubmatch(ri.Path, -1) {
			inPath = append(inPath, m[1])
		}
		params, _ := op["parameters"].([]any)
		for _, p := range params {
			p := p.(map[string]any)
			if p["description"] == "" {
				t.Errorf("%s: parameter %s has no description", k, p["name"])
			}
			if p["in"] == "path" {
				inSpec = append(inSpec, p["name"].(string))
				if p["required"] != true {
					t.Errorf("%s: path parameter %s is not required", k, p["name"])
				}
			}
		}
		if !slices.Equal(inPath, inSpec) {
			t.Errorf("%s: path parameters %v, described %v", k, inPath, inSpec)
		}

		var scopes []string
		for _, s := range asList(op["x-required-scopes"]) {
			scopes = append(scopes, s.(string))
			if !slices.Contains(allScopes(), s.(string)) {
				t.Errorf("%s: %s is not a scope a key can have", k, s)
			}
			if !strings.Contains(op["description"].(string), "`"+s.(string)+"`") {
				t.Errorf("%s: the description does not name the scope %s", k, s)
			}
		}
		if !slices.Equal(scopes, ri.requiredScopes(ri.Method)) {
			t.Errorf("%s: scopes %v, want %v", k, scopes, ri.requiredScopes(ri.Method))
		}
		_, anonymous := op["security"]
		responses := op["responses"].(map[string]any)
		if _, has401 := responses["401"]; anonymous != (ri.Access == Public) || has401 == anonymous {
			t.Errorf("%s (%s): security %v, 401 answer %v", k, ri.Access, op["security"], has401)
		}
	}
	if left != 0 {
		t.Errorf("the description has %d operations that are not routes", left)
	}
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

// allScopes lists the scopes an API key can have.
func allScopes() []string {
	var out []string
	for _, r := range Resources {
		out = append(out, auth.ReadScope(string(r)), auth.WriteScope(string(r)))
	}
	return out
}

// TestOpenAPIRefs: every $ref points to something, and every component is
// used.
func TestOpenAPIRefs(t *testing.T) {
	_, spec := testSpec(t)
	used := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, e := range v {
				walk(e)
			}
		case map[string]any:
			if ref, ok := v["$ref"].(string); ok {
				used[ref] = true
				var at any = spec
				for _, seg := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
					m, _ := at.(map[string]any)
					at = m[seg]
				}
				if at == nil {
					t.Errorf("%s points to nothing", ref)
				}
			}
			for _, e := range v {
				walk(e)
			}
		}
	}
	walk(spec)
	for kind, list := range spec["components"].(map[string]any) {
		if kind == "securitySchemes" {
			continue
		}
		for name := range list.(map[string]any) {
			if !used["#/components/"+kind+"/"+name] {
				t.Errorf("components/%s/%s is not used", kind, name)
			}
		}
	}
}

// TestOpenAPITypeDocs keeps the hand-written field descriptions in step with
// the types they describe.
func TestOpenAPITypeDocs(t *testing.T) {
	names := func(typ reflect.Type) []string {
		var out []string
		for _, f := range jsonFields(typ, 0) {
			out = append(out, f.name)
		}
		return out
	}
	known := map[string][]string{}
	for typ, docs := range typeDocs {
		fields := names(typ)
		if reflect.ValueOf(docs).Pointer() == reflect.ValueOf(prefsDocs).Pointer() {
			continue // shared by two types, checked below
		}
		known[typ.String()] = fields
		for name := range docs {
			if !slices.Contains(fields, name) {
				t.Errorf("typeDocs describes %s.%s, which is not a field", typ, name)
			}
		}
	}
	all := append(names(reflect.TypeFor[prefs.Preferences]()), names(reflect.TypeFor[prefs.Patch]())...)
	for _, name := range all {
		if _, ok := prefsDocs[name]; !ok {
			t.Errorf("the preference %s has no description: add it to prefsDocs in openapi_schema.go", name)
		}
	}
	for name := range prefsDocs {
		if !slices.Contains(all, name) {
			t.Errorf("prefsDocs describes %s, which is not a preference", name)
		}
	}
}

// TestOpenAPISchemas checks the reflection rules on small types.
func TestOpenAPISchemas(t *testing.T) {
	type Embedded struct {
		ID   int64  `json:"id"`
		Name string `json:"name" doc:"hidden by the outer field"`
	}
	type Node struct {
		Embedded
		Name     *string        `json:"name"`
		Kind     *string        `json:"kind" enum:"a,b"`
		Children []Node         `json:"children"`
		Parent   *Node          `json:"parent,omitempty"`
		ReadAt   *int64         `json:"read_at" doc:"null = never"`
		Counts   map[string]int `json:"counts"`
		Extra    json.RawMessage
		Skipped  string `json:"-"`
		hidden   string //nolint:unused // not a JSON field
	}
	type NodeRequest struct {
		Name     string     `json:"name" api:"required"`
		Folder   *string    `json:"folder"`
		ParentID *int64     `json:"parent_id" api:"nullable"`
		Target   optionalID `json:"target"`
	}
	s := newSchemaSet()
	s.body(Node{}, false)
	s.body(NodeRequest{}, true)
	s.body(Page[RoleOption]{}, false)
	s.body(Embedded{}, false)
	s.body(Embedded{}, true)
	for _, p := range s.problems {
		t.Error(p)
	}
	raw, err := marshalPlain(s.components())
	if err != nil {
		t.Fatal(err)
	}
	var got, want bytes.Buffer
	if err := json.Indent(&got, raw, "", " "); err != nil {
		t.Fatal(err)
	}
	if err := json.Indent(&want, []byte(`{
"Embedded":{"type":"object","properties":{"id":{"type":"integer","format":"int64"},"name":{"type":"string","description":"hidden by the outer field"}},"required":["id","name"]},
"EmbeddedInput":{"type":"object","properties":{"id":{"type":"integer","format":"int64"},"name":{"type":"string","description":"hidden by the outer field"}}},
"Node":{"type":"object","properties":{"id":{"type":"integer","format":"int64"},"name":{"type":["string","null"]},"kind":{"type":["string","null"],"enum":["a","b",null]},"children":{"type":"array","items":{"$ref":"#/components/schemas/Node"}},"parent":{"$ref":"#/components/schemas/Node"},"read_at":{"type":["integer","null"],"format":"int64","description":"Unix time in milliseconds; null = never"},"counts":{"type":"object","additionalProperties":{"type":"integer"}},"Extra":{}},"required":["id","name","kind","children","read_at","counts","Extra"]},
"NodeRequest":{"type":"object","properties":{"name":{"type":"string"},"folder":{"type":"string"},"parent_id":{"type":["integer","null"],"format":"int64"},"target":{"type":["integer","null"],"format":"int64"}},"required":["name"]},
"RoleOption":{"type":"object","properties":{"id":{"type":"integer","format":"int64"},"name":{"type":"string"}},"required":["id","name"]},
"RoleOptionPage":{"type":"object","properties":{"items":{"type":"array","items":{"$ref":"#/components/schemas/RoleOption"}},"next_cursor":{"type":["string","null"],"description":"null = the last page"}},"required":["items","next_cursor"]}
}`), "", " "); err != nil {
		t.Fatal(err)
	}
	if got.String() != want.String() {
		t.Errorf("schemas differ (- want, + got)\n%s", lineDiff(want.String(), got.String()))
	}
}

// TestOpenAPIEndpoint: the description is public, cached by the client
// through its ETag, and lists only what this instance offers.
func TestOpenAPIEndpoint(t *testing.T) {
	e := newAuthEnv(t, false)
	h := NewRouter(Deps{DB: e.db, Auth: e.svc, Build: BuildInfo{Version: "v9.8.7"}})
	get := func(header ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/openapi.json", nil)
		for i := 0; i < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	rec := get()
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json; charset=utf-8" || rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("status %d, headers %v", rec.Code, rec.Header())
	}
	var spec struct {
		OpenAPI string
		Info    struct{ Version string }
		Paths   map[string]any
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	if spec.OpenAPI != openAPIVersion || spec.Info.Version != "v9.8.7" {
		t.Errorf("openapi %q, version %q", spec.OpenAPI, spec.Info.Version)
	}
	if spec.Paths["/api/v1/about"] == nil || spec.Paths["/api/v1/documents"] != nil {
		t.Errorf("the description must list the registered routes only, got %d paths", len(spec.Paths))
	}

	etag := rec.Header().Get("ETag")
	if again := get("If-None-Match", etag); etag == "" || again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Errorf("revalidation with %q: status %d, %d bytes", etag, again.Code, again.Body.Len())
	}

	zipped := get("Accept-Encoding", "br, gzip")
	if zipped.Header().Get("Content-Encoding") != "gzip" || zipped.Header().Get("ETag") == etag {
		t.Fatalf("gzip answer: headers %v", zipped.Header())
	}
	zr, err := gzip.NewReader(zipped.Body)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(zr)
	if err != nil || !bytes.Equal(plain, rec.Body.Bytes()) {
		t.Errorf("the gzip body differs from the plain one (%v)", err)
	}

	limited := 0
	for range openAPIPerMin {
		if get().Code == http.StatusTooManyRequests {
			limited++
		}
	}
	if limited == 0 {
		t.Error("the public route is not rate-limited")
	}
}
