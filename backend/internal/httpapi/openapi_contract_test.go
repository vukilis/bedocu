package httpapi

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/vukilis/bedocu/internal/db/dbtest"
)

// The API description is checked against what the handlers really do: every
// request the tests of this package send through authEnv.do (nearly all of
// them) is compared with it, successful bodies included. A mismatch fails
// the package after its tests, naming the request and the test line.

// contract is the checker behind authEnv.do.
var contract contractChecker

func TestMain(m *testing.M) {
	flag.Parse()
	// Benchmarks and load tests must measure the handlers only.
	contract.off = flag.Lookup("test.bench").Value.String() != ""
	code := m.Run()
	if report := contract.report(); report != "" {
		fmt.Print(report)
		code = max(code, 1)
	}
	os.Exit(code)
}

type contractChecker struct {
	off  bool
	once sync.Once
	spec *apiSpec

	mu       sync.Mutex
	problems map[string][]string // problem → test lines
	seen     map[string]bool     // "METHOD path status" of documented routes
}

// check compares an exchange with the description. Requests to routes the
// description leaves out are ignored.
func (c *contractChecker) check(r *http.Request, body string, rec *httptest.ResponseRecorder) {
	if c.off || !strings.HasPrefix(r.URL.Path, "/api/v1/") {
		return
	}
	c.once.Do(func() { c.spec = newAPISpec() })
	route, problems := c.spec.exchange(r, body, rec)
	if route == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil {
		c.seen, c.problems = map[string]bool{}, map[string][]string{}
	}
	c.seen[route+" "+strconv.Itoa(rec.Code)] = true
	if len(problems) == 0 {
		return
	}
	at := testLine()
	for _, p := range problems {
		k := route + ": " + p
		if !slices.Contains(c.problems[k], at) {
			c.problems[k] = append(c.problems[k], at)
		}
	}
}

// testLine finds the innermost caller in a _test.go file that is not one of
// the shared helpers.
func testLine() string {
	pcs := make([]uintptr, 32)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	at := "?"
	for {
		f, more := frames.Next()
		if strings.HasSuffix(f.File, "_test.go") && !strings.HasSuffix(f.File, "openapi_contract_test.go") {
			at = filepath.Base(f.File) + ":" + strconv.Itoa(f.Line)
			if _, fn, _ := strings.Cut(filepath.Base(f.Function), "."); strings.HasPrefix(fn, "Test") {
				return at
			}
		}
		if !more {
			return at
		}
	}
}

func (c *contractChecker) report() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.problems) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("--- FAIL: the API description (doc(...) of the route, doc/enum/api tags of its types) does not match what the tests saw\n")
	for _, p := range slices.Sorted(maps.Keys(c.problems)) {
		at := c.problems[p]
		if len(at) > 3 {
			at = append(slices.Clone(at[:3]), "…")
		}
		fmt.Fprintf(&b, "    %s\n        seen in %s\n", p, strings.Join(at, ", "))
	}
	return b.String()
}

// apiSpec is the description of every route, ready to look up a request.
type apiSpec struct {
	doc map[string]any
	mux *http.ServeMux // finds the route pattern of a request
}

func newAPISpec() *apiSpec {
	routes := everyRoute()
	doc, _ := buildOpenAPI(routes, "test", "")
	raw, err := marshalPlain(doc)
	if err != nil {
		panic(err)
	}
	s := &apiSpec{mux: http.NewServeMux()}
	if err := json.Unmarshal(raw, &s.doc); err != nil {
		panic(err)
	}
	for _, ri := range routes {
		pattern := ri.Path
		if ri.Method != "*" {
			pattern = ri.Method + " " + ri.Path
		}
		s.mux.Handle(pattern, http.NotFoundHandler())
	}
	return s
}

// resolve follows a $ref.
func (s *apiSpec) resolve(v any) map[string]any {
	m, _ := v.(map[string]any)
	ref, ok := m["$ref"].(string)
	if !ok {
		return m
	}
	var at any = s.doc
	for _, seg := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		at = at.(map[string]any)[seg]
	}
	return s.resolve(at)
}

// exchange checks a request and its answer. route is "" when the route is
// not in the description.
func (s *apiSpec) exchange(r *http.Request, body string, rec *httptest.ResponseRecorder) (route string, problems []string) {
	_, pattern := s.mux.Handler(r)
	method, path, _ := strings.Cut(pattern, " ")
	item, _ := s.doc["paths"].(map[string]any)[path].(map[string]any)
	op, ok := item[strings.ToLower(method)].(map[string]any)
	if !ok {
		return "", nil
	}
	responses := op["responses"].(map[string]any)
	status := strconv.Itoa(rec.Code)
	resp := s.resolve(responses[status])

	if rec.Code >= 400 {
		var e ErrorBody
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
			return pattern, []string{status + " answer is not JSON"}
		}
		// The default answer covers these.
		if rec.Code >= 500 || rec.Code == http.StatusRequestEntityTooLarge && e.Error.Code == CodeBadRequest {
			return pattern, nil
		}
		var codes []string
		for _, c := range asList(resp["x-error-codes"]) {
			codes = append(codes, c.(map[string]any)["code"].(string))
		}
		if !slices.Contains(codes, e.Error.Code) {
			p := fmt.Sprintf("answer %s %s is not documented: add its code to fails(...)", status, e.Error.Code)
			if rec.Code == http.StatusNotFound {
				p += " (or the test's environment does not register this route)"
			}
			return pattern, []string{p}
		}
	} else {
		if resp == nil {
			if rec.Code == http.StatusNotModified {
				return pattern, nil
			}
			return pattern, []string{"answer " + status + " is not documented"}
		}
		problems = s.request(op, r, body)
	}
	return pattern, append(problems, s.answer(resp, rec)...)
}

// request checks an accepted request: its parameters and JSON body are
// documented, and what is documented as required was there.
func (s *apiSpec) request(op map[string]any, r *http.Request, body string) []string {
	var problems []string
	query := r.URL.Query()
	for _, p := range asList(op["parameters"]) {
		p := p.(map[string]any)
		name := p["name"].(string)
		var sent []string
		switch p["in"] {
		case "query":
			sent = query[name]
			delete(query, name)
		case "header":
			sent = r.Header.Values(name)
		default:
			continue
		}
		if p["required"] == true && len(sent) == 0 {
			problems = append(problems, fmt.Sprintf("parameter %s is documented as required, but the request worked without it", name))
		}
		for _, v := range sent {
			if v != "" {
				problems = append(problems, s.param(p, v)...)
			}
		}
	}
	for name := range query {
		problems = append(problems, fmt.Sprintf("query parameter %s is not documented", name))
	}

	content, _ := s.resolve(op["requestBody"])["content"].(map[string]any)
	if media, ok := content["application/json"].(map[string]any); ok {
		data := normalizeJSONKeys([]byte(body))
		// An empty type counts as left out everywhere; that needs no mention.
		data = bytes.ReplaceAll(data, []byte(`"type":""`), []byte(`"type":"documentation"`))
		problems = append(problems, s.json("request", media["schema"], data)...)
	} else if content == nil && body != "" {
		problems = append(problems, "the request has a body, but none is documented")
	}
	return problems
}

// param checks the text of a query parameter or header.
func (s *apiSpec) param(p map[string]any, v string) []string {
	schema := p["schema"].(map[string]any)
	name := p["name"].(string)
	switch schema["type"] {
	case "integer":
		if _, err := strconv.ParseInt(v, 10, 64); err != nil {
			return []string{fmt.Sprintf("parameter %s is documented as an integer, but %q worked", name, v)}
		}
	case "boolean":
		if _, err := strconv.ParseBool(v); err != nil {
			return []string{fmt.Sprintf("parameter %s is documented as a boolean, but %q worked", name, v)}
		}
	}
	if enum := asList(schema["enum"]); enum != nil && !slices.Contains(enum, any(v)) {
		return []string{fmt.Sprintf("parameter %s: %q worked, but is not a documented value", name, v)}
	}
	return nil
}

// answer checks a body against the documented response.
func (s *apiSpec) answer(resp map[string]any, rec *httptest.ResponseRecorder) []string {
	content, _ := resp["content"].(map[string]any)
	where := "answer " + strconv.Itoa(rec.Code)
	if content == nil {
		if rec.Body.Len() > 0 {
			return []string{where + " has a body, but none is documented"}
		}
		return nil
	}
	got, _, _ := mime.ParseMediaType(rec.Header().Get("Content-Type"))
	media, ok := content[got].(map[string]any)
	if !ok {
		if content["*/*"] != nil {
			return nil
		}
		return []string{where + " has the content type " + got + ", which is not documented"}
	}
	if got != "application/json" {
		return nil
	}
	return s.json(where, media["schema"], rec.Body.Bytes())
}

func (s *apiSpec) json(where string, schema any, body []byte) []string {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return []string{where + " is not JSON: " + err.Error()}
	}
	return s.value(where, schema, v)
}

// value validates v against a schema: the JSON Schema keywords the generator
// uses, plus no property may be undocumented.
func (s *apiSpec) value(at string, schema, v any) []string {
	m := s.resolve(schema)
	var problems []string
	for keyword := range m {
		switch keyword {
		case "type", "enum", "properties", "required", "items", "additionalProperties", "anyOf", "description", "format", "contentEncoding":
		default:
			problems = append(problems, at+": this check does not know the schema keyword "+keyword)
		}
	}
	if options := asList(m["anyOf"]); options != nil {
		var best []string
		for i, o := range options {
			p := s.value(at, o, v)
			if len(p) == 0 {
				return problems
			}
			if i == 0 || len(p) < len(best) {
				best = p
			}
		}
		return append(problems, best...)
	}
	if want := typeNames(m["type"]); want != nil {
		got := jsonType(v)
		if !slices.Contains(want, got) && (got != "integer" || !slices.Contains(want, "number")) {
			return append(problems, fmt.Sprintf("%s is documented as %s, but is %s", at, strings.Join(want, " or "), got))
		}
	}
	if enum := asList(m["enum"]); enum != nil && !slices.Contains(enum, v) {
		problems = append(problems, fmt.Sprintf("%s: %v is not a documented value", at, v))
	}
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			problems = append(problems, s.value(at+"[]", m["items"], e)...)
		}
	case map[string]any:
		if m["type"] == nil {
			return problems // documented as anything
		}
		props, _ := m["properties"].(map[string]any)
		for name, e := range v {
			switch {
			case props[name] != nil:
				problems = append(problems, s.value(at+"."+name, props[name], e)...)
			case m["additionalProperties"] != nil:
				problems = append(problems, s.value(at+".*", m["additionalProperties"], e)...)
			default:
				problems = append(problems, at+"."+name+" is not documented")
			}
		}
		for _, name := range asList(m["required"]) {
			if _, ok := v[name.(string)]; !ok {
				problems = append(problems, fmt.Sprintf("%s.%s is documented as always there, but is missing", at, name))
			}
		}
	}
	return problems
}

func typeNames(v any) []string {
	switch v := v.(type) {
	case string:
		return []string{v}
	case []any:
		out := make([]string, len(v))
		for i, t := range v {
			out[i] = t.(string)
		}
		return out
	}
	return nil
}

func jsonType(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case json.Number:
		if _, err := v.Int64(); err == nil {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	}
	return "object"
}

// TestOpenAPIContract walks through the API like a client would and checks
// every request and answer against the description.
func TestOpenAPIContract(t *testing.T) {
	e := newFullEnv(t, t.TempDir(), dbtest.Open(t), true)
	spec := newAPISpec()
	called := map[string]bool{}
	call := func(status int, user, method, path, body string, opts ...reqOpt) *httptest.ResponseRecorder {
		t.Helper()
		rec := e.as(user, method, path, body, opts...)
		if rec.Code != status {
			t.Fatalf("%s %s: status %d, want %d: %s", method, path, rec.Code, status, rec.Body.String())
		}
		r := httptest.NewRequest(method, path, nil)
		for _, o := range opts {
			o(r)
		}
		route, problems := spec.exchange(r, body, rec)
		if route == "" {
			t.Errorf("%s %s is not in the description", method, path)
		}
		for _, p := range problems {
			t.Errorf("%s: %s", route, p)
		}
		called[route] = true
		return rec
	}
	ifMatch := func(v int64) reqOpt { return withHeader("If-Match", strconv.FormatInt(v, 10)) }
	const api = "/api/v1/"

	// The account.
	call(200, "alice", "GET", api+"me", "")
	call(200, "alice", "PATCH", api+"me", `{"display_name":"Alice A."}`)
	call(409, "alice", "PATCH", api+"me", `{"username":"bob"}`)
	call(400, "alice", "PATCH", api+"me", `{"username":"no spaces"}`)
	call(200, "alice", "GET", api+"me/preferences", "")
	call(200, "alice", "PATCH", api+"me/preferences", `{"theme":"dark","note_text_size":18,"shortcuts":{"tags":"Alt+N"},"start_view":"recent"}`)
	call(400, "alice", "PATCH", api+"me/preferences", `{"theme":"pink"}`)
	call(200, "alice", "DELETE", api+"me/preferences", "")
	call(200, "alice", "GET", api+"about", "")
	call(200, "alice", "GET", api+"config", "")
	call(200, "alice", "GET", api+"directory?q=bo&limit=5", "")
	call(200, "alice", "GET", api+"openapi.json", "")

	// Projects, collections and who has access.
	project := decodeBody[ProjectResponse](t, call(201, "alice", "POST", api+"projects", `{"name":"Docs"}`))
	call(409, "alice", "POST", api+"projects", `{"name":"docs"}`)
	call(400, "alice", "POST", api+"projects", `{"name":" "}`)
	inProject := fmt.Sprintf(api+"projects/%d", project.ID)
	call(200, "alice", "PATCH", inProject, `{"icon":"book","color":"blue"}`)
	call(400, "alice", "PATCH", inProject, `{"color":"plaid"}`)
	call(404, "bob", "PATCH", inProject, `{"name":"Mine"}`)
	call(200, "alice", "GET", api+"projects", "")
	coll := decodeBody[CollectionResponse](t, call(201, "alice", "POST", inProject+"/collections", `{"name":"Guides"}`))
	call(409, "alice", "POST", inProject+"/collections", `{"name":"Guides"}`)
	call(200, "alice", "GET", inProject+"/collections", "")
	inColl := fmt.Sprintf(api+"collections/%d", coll.ID)
	call(200, "alice", "PATCH", inColl, `{"name":"Handbook"}`)
	bob := fmt.Sprintf("/permissions/users/%d", e.ids["bob"])
	call(400, "alice", "PUT", inColl+bob, `{"access":"read"}`)
	call(200, "alice", "PUT", inProject+bob, `{"access":"write"}`)
	call(200, "alice", "PUT", inColl+bob, `{"access":"manage"}`)
	call(200, "alice", "GET", inColl+"/permissions", "")
	call(200, "alice", "DELETE", inColl+bob, "")
	group := decodeBody[GroupResponse](t, e.as("admin", "POST", api+"admin/groups", `{"name":"Writers"}`))
	call(200, "alice", "PUT", fmt.Sprintf("%s/permissions/groups/%d", inProject, group.ID), `{"access":"view"}`)
	call(200, "alice", "GET", inProject+"/permissions", "")
	call(200, "alice", "DELETE", fmt.Sprintf("%s/permissions/groups/%d", inProject, group.ID), "")
	call(200, "alice", "GET", inProject+"/members", "")

	// Documents: create, read, list, save with If-Match, lock, move.
	doc := decodeBody[DocumentResponse](t, call(201, "alice", "POST", api+"documents",
		fmt.Sprintf(`{"project_id":%d,"collection_id":%d,"folder":"api/v2","title":"Setup","content":"# Setup\n#ops walrus @bob","type":"install"}`, project.ID, coll.ID)))
	call(400, "alice", "POST", api+"documents", fmt.Sprintf(`{"project_id":%d,"title":"X","type":"poem"}`, project.ID))
	call(400, "alice", "POST", api+"documents", fmt.Sprintf(`{"project_id":%d,"title":"X","folder":"a"}`, project.ID))
	call(404, "alice", "POST", api+"documents", `{"project_id":999,"title":"X"}`)
	inDoc := fmt.Sprintf(api+"documents/%d", doc.ID)
	call(200, "alice", "GET", inDoc, "")
	call(404, "alice", "GET", api+"documents/999", "")
	call(200, "alice", "GET", inProject+"/documents?limit=1", "")
	call(400, "alice", "GET", inProject+"/documents?cursor=nonsense", "")
	saved := decodeBody[DocumentResponse](t, call(200, "alice", "PUT", inDoc, `{"title":"Setup","content":"# Setup\nnew #ops walrus @bob"}`, ifMatch(doc.Version)))
	call(428, "alice", "PUT", inDoc, `{"title":"Setup","content":"x"}`)
	call(409, "alice", "PUT", inDoc, `{"title":"Setup","content":"x"}`, ifMatch(doc.Version))
	call(200, "bob", "PUT", inDoc+"/lock", `{"token":"0123456789abcdef"}`)
	call(423, "alice", "PUT", inDoc+"/lock", `{"token":"fedcba9876543210"}`)
	call(423, "alice", "PUT", inDoc, `{"title":"Setup","content":"x"}`, ifMatch(saved.Version))
	call(200, "alice", "GET", inDoc+"/lock", "")
	call(204, "bob", "DELETE", inDoc+"/lock", "", withHeader(LockTokenHeader, "0123456789abcdef"))
	moved := decodeBody[DocumentResponse](t, call(200, "alice", "POST", inDoc+"/move", `{"collection_id":null,"folder":""}`, ifMatch(saved.Version)))
	versions := decodeBody[VersionPage](t, call(200, "alice", "GET", inDoc+"/versions", ""))
	version := fmt.Sprintf("%s/versions/%d", inDoc, versions.Items[len(versions.Items)-1].ID)
	call(200, "alice", "GET", version, "")
	call(200, "alice", "POST", version+"/restore", "", ifMatch(moved.Version))
	call(200, "alice", "GET", inDoc+"/backlinks", "")
	call(200, "alice", "GET", api+"documents/recent?limit=5", "")
	call(200, "alice", "GET", api+"documents/resolve?path=docs/setup", "")
	copied := decodeBody[DocumentResponse](t, call(201, "alice", "POST", inDoc+"/duplicate", ""))

	// Search and tags.
	call(200, "alice", "GET", api+"search?q=walrus&type=install", "")
	call(400, "alice", "GET", api+"search?q=walrus&type=poem", "")
	call(200, "alice", "GET", api+"tags?limit=10", "")
	call(200, "alice", "GET", api+"tags/documents?tag=ops", "")
	call(200, "alice", "POST", api+"tags/rename", `{"from":"ops","to":"operations"}`)
	call(400, "alice", "POST", api+"tags/rename", `{"from":"ops","to":"#"}`)
	call(200, "alice", "POST", api+"tags/remove", `{"tag":"operations"}`)

	// Templates.
	tpl := decodeBody[TemplateResponse](t, call(201, "alice", "POST", api+"templates", fmt.Sprintf(`{"project_id":%d,"name":"Report","content":"# {{title}}"}`, project.ID)))
	call(403, "alice", "POST", api+"templates", `{"name":"For all","content":"x"}`)
	call(200, "alice", "GET", api+"templates", "")
	call(200, "alice", "PATCH", fmt.Sprintf(api+"templates/%d", tpl.ID), `{"name":"Weekly report"}`)
	call(200, "alice", "GET", fmt.Sprintf(api+"templates/%d", tpl.ID), "")
	call(204, "alice", "DELETE", fmt.Sprintf(api+"templates/%d", tpl.ID), "")

	// Notifications: bob was mentioned and follows the document.
	call(200, "bob", "PUT", inDoc+"/subscription", "")
	list := decodeBody[NotificationPage](t, call(200, "bob", "GET", api+"me/notifications", ""))
	if len(list.Items) == 0 {
		t.Fatal("bob has no notification to check")
	}
	call(200, "bob", "GET", api+"me/notifications/unread", "")
	call(204, "bob", "POST", api+"me/notifications/read", fmt.Sprintf(`{"id":%d}`, list.Items[0].ID))
	call(204, "bob", "POST", api+"me/notifications/seen", "")
	call(204, "bob", "DELETE", fmt.Sprintf(api+"me/notifications/%d", list.Items[0].ID), "")

	// Public links, attachments, the archive.
	share := decodeBody[ShareResponse](t, call(201, "alice", "POST", inDoc+"/shares", `{"expires_in_days":7}`))
	call(409, "alice", "POST", inDoc+"/shares", `{}`)
	call(200, "alice", "GET", inDoc+"/shares", "")
	call(200, "alice", "GET", api+"public/shares/"+share.Token, "")
	call(204, "alice", "DELETE", fmt.Sprintf("%s/shares/%d", inDoc, share.ID), "")
	file, contentType := multipartBody(t, "file", "notes.txt", []byte("plain text"))
	upload := decodeBody[AttachmentResponse](t, call(201, "alice", "POST", inProject+"/attachments", file, withHeader("Content-Type", contentType)))
	call(200, "alice", "GET", api+"attachments", "")
	call(200, "alice", "GET", inProject+"/attachments/"+upload.StoredName, "")
	call(204, "alice", "DELETE", fmt.Sprintf(api+"attachments/%d", upload.ID), "")
	call(204, "alice", "DELETE", fmt.Sprintf(api+"documents/%d", copied.ID), "")
	call(200, "alice", "GET", api+"archive", "")
	call(200, "alice", "POST", fmt.Sprintf(api+"archive/%d/restore", copied.ID), "")
	call(409, "alice", "DELETE", inProject, "")
	call(200, "alice", "GET", api+"me/logs?category=document&limit=5", "")

	if len(called) < 50 {
		t.Errorf("only %d operations were checked", len(called))
	}
}

// TestContractCheck: the check itself notices what it is there for.
func TestContractCheck(t *testing.T) {
	spec := newAPISpec()
	const project = `{"id":1,"name":"Docs","slug":"docs","owner_id":1,"owner_username":"alice","icon":"","color":"","owned":true,"shared":false,` +
		`"can_read":true,"can_write":true,"can_read_any":true,"can_write_any":true,"can_manage":true,"can_rename":true,"document_count":0}`
	tests := []struct {
		name         string
		method, path string
		body         string
		status       int
		answer       string
		want         string // "" = fine
	}{
		{"fine", "POST", "projects", `{"Name":"Docs"}`, 201, project, ""},
		{"undocumented field", "POST", "projects", `{"name":"Docs"}`, 201, strings.Replace(project, `{`, `{"secret":1,`, 1), "answer 201.secret is not documented"},
		{"missing field", "POST", "projects", `{"name":"Docs"}`, 201, strings.Replace(project, `"slug":"docs",`, ``, 1), "answer 201.slug is documented as always there, but is missing"},
		{"wrong type", "POST", "projects", `{"name":"Docs"}`, 201, strings.Replace(project, `"id":1`, `"id":"1"`, 1), "answer 201.id is documented as integer, but is string"},
		{"null", "POST", "projects", `{"name":"Docs"}`, 201, strings.Replace(project, `"docs"`, `null`, 1), "answer 201.slug is documented as string, but is null"},
		{"value outside the enum", "POST", "projects", `{"name":"Docs"}`, 201, strings.Replace(project, `"color":""`, `"color":"plaid"`, 1), "answer 201.color: plaid is not a documented value"},
		{"inside a list", "GET", "projects", "", 200, `{"items":[` + strings.Replace(project, `"owned":true`, `"owned":1`, 1) + `]}`, "answer 200.items[].owned is documented as boolean, but is integer"},
		{"wrong status", "POST", "projects", `{"name":"Docs"}`, 200, project, "answer 200 is not documented"},
		{"required field not sent", "POST", "projects", `{}`, 201, project, "request.name is documented as always there, but is missing"},
		{"undocumented request field", "POST", "projects", `{"name":"Docs","icon":"x"}`, 201, project, "request.icon is not documented"},
		{"undocumented parameter", "GET", "projects?all=1", "", 200, `{"items":[]}`, "query parameter all is not documented"},
		{"required parameter not sent", "GET", "search", "", 200, `{"items":[],"next_cursor":null}`, "parameter q is documented as required, but the request worked without it"},
		{"undocumented error code", "POST", "projects", `{"name":"Docs"}`, 409, `{"error":{"code":"conflict","message":"x"}}`, "answer 409 conflict is not documented: add its code to fails(...)"},
		{"documented error", "POST", "projects", `{"name":"Docs"}`, 409, `{"error":{"code":"project_name_taken","message":"x"}}`, ""},
		{"body where none is documented", "DELETE", "projects/1", "", 204, `{}`, "answer 204 has a body, but none is documented"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "application/json; charset=utf-8")
			rec.WriteHeader(tt.status)
			rec.Body.WriteString(tt.answer)
			route, problems := spec.exchange(httptest.NewRequest(tt.method, "/api/v1/"+tt.path, nil), tt.body, rec)
			if route == "" {
				t.Fatal("route not found")
			}
			var want []string
			if tt.want != "" {
				want = []string{tt.want}
			}
			if !slices.Equal(problems, want) {
				t.Errorf("problems %q, want %q", problems, want)
			}
		})
	}
}
