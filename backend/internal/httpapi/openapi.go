package httpapi

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/vukilis/bedocu/internal/auth"
)

// The API description (v9.0.0): an OpenAPI 3.1 document generated from the
// route registry (routes.go), the routes' docs (routedoc.go) and the Go
// types of their bodies (openapi_schema.go). It lists the routes an API key
// can use plus the documented public ones; admin, session-only and sign-in
// routes stay out. Settings → Developer → API docs is drawn from it.

const openAPIVersion = "3.1.0"

// openAPIPerMin is the per-IP rate limit of the description (it is public).
const openAPIPerMin = 120

// openAPIIntro is the document's description (Markdown).
const openAPIIntro = `The HTTP API of bedocu.

**Authentication.** Send an API key with every request: ` + "`Authorization: Bearer bdk_…`" + `. Keys are made in Settings → Developer → API keys. An app that acts for other users gets access tokens (` + "`bdo_…`" + `) through OAuth 2.0 instead and sends them the same way. A key or token acts as its user: it sees and changes only what they can, and only in the areas its scopes allow (a write scope includes reading).

**Formats.** Bodies are JSON with snake_case fields. Times are unix milliseconds. Fields may be added at any time, so ignore the ones you don't know.

**Pages.** A paginated list answers ` + "`items` and `next_cursor`" + `. Send ` + "`next_cursor` back as `?cursor=`" + ` until it is null.

**Saving documents.** Changes to a document need ` + "`If-Match: <version>`" + `. If someone changed it meanwhile the answer is 409 with the current document; if someone is editing it, 423.

**Errors.** Every error answers ` + "`{\"error\": {\"code\", \"message\"}}`" + `: the code is stable, the message is for people.

**Rate limit.** 600 requests per minute for each key, and for each user of an OAuth app; then 429 with ` + "`Retry-After`" + ` in seconds.`

type resourceDoc struct {
	Resource Resource
	Text     string
}

// resourceDocs describes the resources (the document's tags), in the order
// they are listed.
var resourceDocs = []resourceDoc{
	{ResDocuments, "Documents, their versions, links, edit locks and readers"},
	{ResProjects, "Projects, their members and permissions"},
	{ResCollections, "Collections and folders inside projects"},
	{ResTemplates, "Templates for new documents"},
	{ResTags, "The #tags used in documents"},
	{ResAttachments, "Files attached to documents"},
	{ResSearch, "Full-text search"},
	{ResArchive, "Archived documents"},
	{ResShares, "Public links to documents"},
	{ResNotifications, "Your notifications and the documents you follow"},
	{ResMe, "Your account, preferences, activity log and backup"},
	{ResUsers, "Avatars of other users"},
	{ResEmojis, "Custom emojis and their images"},
	{ResMeta, "About this instance, its settings and directory"},
	{ResPublic, "Documents shared with a public link; no API key needed"},
}

// standardErrors are the codes every request can answer, by status. A
// status with exactly these is a shared response component.
var standardErrors = map[int]struct {
	Name  string
	Text  string
	Codes []string
}{
	http.StatusBadRequest:      {"BadRequest", "The request is invalid", []string{CodeBadRequest}},
	http.StatusUnauthorized:    {"Unauthorized", "Not authenticated", []string{CodeUnauthorized, CodeInvalidToken}},
	http.StatusForbidden:       {"Forbidden", "Not allowed", []string{CodeForbidden, CodeInsufficientScope, CodePasswordChangeRequired}},
	http.StatusNotFound:        {"NotFound", "Not found", []string{CodeNotFound}},
	http.StatusTooManyRequests: {"TooManyRequests", "Rate limit reached", []string{CodeTooManyRequests}},
}

// keyUsable reports whether an API key can use the route.
func (ri routeInfo) keyUsable() bool {
	return !ri.SessionOnly && (ri.Access == Read || ri.Access == Write || ri.Access == Self)
}

// inOpenAPI reports whether the route is part of the API description.
func (ri routeInfo) inOpenAPI() bool {
	return ri.Doc != nil && !ri.SessionOnly && ri.Access != Admin
}

// openAPIBuilder collects the document; problems are mistakes in the
// routes' docs, which the tests report.
type openAPIBuilder struct {
	schemas  *schemaSet
	oauth    bool // the OAuth provider is on
	problems []string
}

func hasRoute(routes []routeInfo, method, path string) bool {
	return slices.ContainsFunc(routes, func(ri routeInfo) bool { return ri.Method == method && ri.Path == path })
}

// oauthScheme describes the OAuth provider (oauth.go): its addresses and
// the scopes an app can ask for.
func oauthScheme(baseURL string) object {
	base := strings.TrimSuffix(baseURL, "/")
	scopes := object{}
	for _, s := range apiKeyScopes {
		i := slices.IndexFunc(resourceDocs, func(d resourceDoc) bool { return string(d.Resource) == s.Resource })
		text := resourceDocs[i].Text
		scopes = append(scopes, member{auth.ReadScope(s.Resource), "Read: " + text})
		if s.Write {
			scopes = append(scopes, member{auth.WriteScope(s.Resource), "Read and change: " + text})
		}
	}
	return object{
		{"type", "oauth2"},
		{"description", "For apps an admin registered in Admin → Applications: authorization code flow with PKCE (S256) and a client secret."},
		{"flows", object{{"authorizationCode", object{
			{"authorizationUrl", base + "/oauth/authorize"}, {"tokenUrl", base + oauthTokenPath}, {"refreshUrl", base + oauthTokenPath},
			{"scopes", scopes},
		}}}},
	}
}

// buildOpenAPI describes routes (sorted by path, then method).
func buildOpenAPI(routes []routeInfo, version, baseURL string) (object, []string) {
	b := &openAPIBuilder{schemas: newSchemaSet()}
	if baseURL == "" {
		baseURL = "/"
	}

	paths, used := object{}, map[Resource]bool{}
	for _, ri := range routes {
		if !ri.inOpenAPI() {
			continue
		}
		used[ri.Resource] = true
		op := member{strings.ToLower(ri.Method), b.operation(ri)}
		if n := len(paths); n > 0 && paths[n-1].key == ri.Path {
			paths[n-1].value = append(paths[n-1].value.(object), op)
		} else {
			paths = append(paths, member{ri.Path, object{op}})
		}
	}

	tags := []object{}
	for _, r := range resourceDocs {
		if used[r.Resource] {
			tags = append(tags, object{{"name", r.Resource}, {"description", r.Text}})
		}
		delete(used, r.Resource)
	}
	for r := range used {
		b.problem("resource %q has no description (add it to resourceDocs in openapi.go)", r)
	}

	responses := object{}
	for _, status := range sortedStatuses(standardErrors) {
		std := standardErrors[status]
		responses = append(responses, member{std.Name, b.errorResponse(status, std.Codes)})
	}
	responses = append(responses, member{"Error", object{
		{"description", "Any other error, e.g. 413 for a body that is too large or 500 for a fault of the server"},
		{"content", jsonContent(b.schemas.body(ErrorBody{}, false))},
	}})

	schemes := object{{"apiKey", object{
		{"type", "http"}, {"scheme", "bearer"}, {"bearerFormat", "bdk_<prefix>_<secret>"},
		{"description", "An API key from Settings → Developer → API keys. The scopes a request needs are in its description and in `x-required-scopes`."},
	}}}
	if b.oauth = hasRoute(routes, http.MethodPost, oauthTokenPath); b.oauth {
		schemes = append(schemes, member{"oauth2", oauthScheme(baseURL)})
	}

	out := object{
		{"openapi", openAPIVersion},
		{"info", object{{"title", "bedocu API"}, {"version", version}, {"description", openAPIIntro}}},
		{"servers", []object{{{"url", baseURL}}}},
		{"security", []object{{{"apiKey", []string{}}}}},
		{"tags", tags},
		{"paths", paths},
		{"components", object{
			{"securitySchemes", schemes},
			{"responses", responses},
			{"schemas", b.schemas.components()},
		}},
	}
	return out, append(b.problems, b.schemas.problems...)
}

func (b *openAPIBuilder) problem(format string, args ...any) {
	b.problems = append(b.problems, fmt.Sprintf(format, args...))
}

func jsonContent(schema object) object {
	return object{{"application/json", object{{"schema", schema}}}}
}

func (b *openAPIBuilder) operation(ri routeInfo) object {
	rd := ri.Doc
	where := ri.Method + " " + ri.Path
	if rd.Summary == "" || strings.HasSuffix(rd.Summary, ".") {
		b.problem("%s: doc needs a summary without a full stop", where)
	}

	scopes := ri.requiredScopes(ri.Method)
	text := rd.Detail
	if len(scopes) > 0 {
		line := "Required scope: `" + scopes[0] + "`"
		if len(scopes) > 1 {
			line = "Required scopes: `" + strings.Join(scopes, "`, `") + "`"
		}
		text = strings.TrimPrefix(text+"\n\n"+line, "\n\n")
	}

	op := object{{"tags", []Resource{ri.Resource}}, {"summary", rd.Summary}, {"description", text}, {"operationId", operationID(ri)}}
	if ri.Access == Public {
		op = append(op, member{"security", []object{}})
	} else {
		if b.oauth {
			op = append(op, member{"security", []object{{{"apiKey", []string{}}}, {{"oauth2", scopes}}}})
		}
		op = append(op, member{"x-required-scopes", scopes})
	}
	if params := b.parameters(ri, where); len(params) > 0 {
		op = append(op, member{"parameters", params})
	}
	if body := b.requestBody(rd); body != nil {
		op = append(op, member{"requestBody", body})
	}
	return append(op, member{"responses", b.responses(ri, where)})
}

var pathParam = regexp.MustCompile(`\{([a-z_]+)\}`)

// operationID names the operation for generated clients: GET
// /api/v1/documents/{id}/versions → getDocumentsByIdVersions.
func operationID(ri routeInfo) string {
	id := strings.ToLower(ri.Method)
	for _, seg := range strings.Split(strings.TrimPrefix(ri.Path, "/api/v1/"), "/") {
		if m := pathParam.FindStringSubmatch(seg); m != nil {
			seg = "by_" + m[1]
		}
		for _, word := range strings.FieldsFunc(seg, func(r rune) bool { return !unicode.IsLetter(r) }) {
			id += capitalize(word)
		}
	}
	return id
}

func (b *openAPIBuilder) parameters(ri routeInfo, where string) []object {
	var out []object
	segs := strings.Split(ri.Path, "/")
	custom := map[string]string{}
	for _, p := range ri.Doc.Params {
		if p.In == "path" {
			custom[p.Name] = p.Text
		}
	}
	for i, seg := range segs {
		m := pathParam.FindStringSubmatch(seg)
		if m == nil {
			continue
		}
		name := m[1]
		text, ok := custom[name]
		if !ok {
			text = pathParamText(segs[i-1], name)
		}
		delete(custom, name)
		schema := object{{"type", "integer"}, {"format", "int64"}}
		if name == "name" || name == "token" {
			schema = object{{"type", "string"}}
		}
		out = append(out, object{{"name", name}, {"in", "path"}, {"required", true}, {"description", text}, {"schema", schema}})
	}
	for name := range custom {
		b.problem("%s: pathText names {%s}, which is not in the path", where, name)
	}
	for _, p := range ri.Doc.Params {
		if p.In == "path" {
			continue
		}
		schema := object{{"type", p.Type}}
		if values := b.schemas.enum(p.Enum); len(values) > 0 {
			schema = withEnum(schema, values)
		}
		if p.Default != nil {
			schema = append(schema, member{"default", p.Default})
		}
		o := object{{"name", p.Name}, {"in", p.In}}
		if p.Required {
			o = append(o, member{"required", true})
		}
		out = append(out, append(o, member{"description", p.Text}, member{"schema", schema}))
	}
	return out
}

// pathParamText describes a path parameter from the segment before it:
// documents/{id} is the document id, permissions/users/{subject_id} the
// user id, permissions/{role_id} the role id.
func pathParamText(before, name string) string {
	thing := strings.TrimSuffix(before, "s")
	kind := name[strings.LastIndexByte(name, '_')+1:]
	if name != kind && name != "subject_id" {
		thing = strings.ReplaceAll(strings.TrimSuffix(name, "_"+kind), "_", " ")
	}
	return capitalize(thing) + " " + kind
}

func (b *openAPIBuilder) requestBody(rd *routeDoc) object {
	var content object
	switch {
	case rd.Request != nil:
		content = jsonContent(b.schemas.body(rd.Request, true))
	case rd.Upload != "":
		content = object{{"multipart/form-data", object{{"schema", object{
			{"type", "object"},
			{"properties", object{{"file", object{{"type", "string"}, {"format", "binary"}, {"description", rd.Upload}}}}},
			{"required", []string{"file"}},
		}}}}}
	case rd.RawType != "":
		return object{{"description", rd.RawText}, {"required", true}, {"content", binaryContent(rd.RawType)}}
	default:
		return nil
	}
	return object{{"required", true}, {"content", content}}
}

func binaryContent(mediaTypes ...string) object {
	out := make(object, len(mediaTypes))
	for i, t := range mediaTypes {
		out[i] = member{t, object{{"schema", object{{"type", "string"}, {"format", "binary"}}}}}
	}
	return out
}

func (b *openAPIBuilder) responses(ri routeInfo, where string) object {
	rd := ri.Doc
	ok := object{{"description", http.StatusText(rd.Status)}}
	switch {
	case rd.Response != nil:
		ok = append(ok, member{"content", jsonContent(b.schemas.body(rd.Response, false))})
	case len(rd.Files) > 0:
		ok = append(ok, member{"content", binaryContent(rd.Files...)})
	case rd.Status != http.StatusNoContent:
		b.problem("%s: doc says nothing about the answer (returns, creates, returnsFile or returnsNothing)", where)
	}
	out := object{{strconv.Itoa(rd.Status), ok}}

	byStatus := errorCodes(ri)
	for _, code := range rd.Errors {
		if _, known := errorDocs[code]; !known {
			b.problem("%s: error code %q has no description (add it to errorDocs in routedoc.go)", where, code)
		}
	}
	for _, status := range sortedStatuses(byStatus) {
		var resp object
		if std, shared := standardErrors[status]; shared && slices.Equal(byStatus[status], std.Codes) {
			resp = object{{"$ref", "#/components/responses/" + std.Name}}
		} else {
			resp = b.errorResponse(status, byStatus[status])
		}
		out = append(out, member{strconv.Itoa(status), resp})
	}
	return append(out, member{"default", object{{"$ref", "#/components/responses/Error"}}})
}

// errorCodes lists the documented error codes of a route by status: the
// ones that follow from the route itself, then those of its fails(...).
func errorCodes(ri routeInfo) map[int][]string {
	rd := ri.Doc
	statuses := []int{http.StatusTooManyRequests}
	if ri.Access != Public {
		statuses = append(statuses, http.StatusUnauthorized, http.StatusForbidden)
	}
	if strings.Contains(ri.Path, "{") {
		statuses = append(statuses, http.StatusNotFound)
	}
	checked := slices.ContainsFunc(rd.Params, func(p paramDoc) bool { return p.Type == "integer" || p.Required || p.Enum != "" })
	if checked || rd.Request != nil || rd.Upload != "" || rd.RawType != "" {
		statuses = append(statuses, http.StatusBadRequest)
	}
	out := map[int][]string{}
	for _, s := range statuses {
		out[s] = slices.Clone(standardErrors[s].Codes)
	}
	for _, code := range rd.Errors {
		if d, known := errorDocs[code]; known && !slices.Contains(out[d.Status], code) {
			out[d.Status] = append(out[d.Status], code)
		}
	}
	return out
}

// errorResponse describes the answer of an error status; x-error-codes
// lists its codes for the docs page.
func (b *openAPIBuilder) errorResponse(status int, codes []string) object {
	var lines []string
	var list, bodies []object
	for _, code := range codes {
		d := errorDocs[code]
		lines = append(lines, "- `"+code+"`: "+d.Text)
		list = append(list, object{{"code", code}, {"description", d.Text}})
		body := b.schemas.body(ErrorBody{}, false)
		if d.Body != nil {
			body = b.schemas.body(d.Body, false)
		}
		if !slices.ContainsFunc(bodies, func(o object) bool { return o[0].value == body[0].value }) {
			bodies = append(bodies, body)
		}
	}
	title := http.StatusText(status)
	if std, ok := standardErrors[status]; ok {
		title = std.Text
	}
	schema := bodies[0]
	if len(bodies) > 1 {
		schema = object{{"anyOf", bodies}}
	}
	out := object{{"description", title + "\n\n" + strings.Join(lines, "\n")}}
	if status == http.StatusTooManyRequests {
		out = append(out, member{"headers", object{{"Retry-After", object{
			{"description", "Seconds to wait"}, {"schema", object{{"type", "integer"}}},
		}}}})
	}
	return append(out, member{"content", jsonContent(schema)}, member{"x-error-codes", list})
}

func sortedStatuses[T any](m map[int]T) []int {
	out := make([]int, 0, len(m))
	for s := range m {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

// openAPIFile is the generated document as it is served.
type openAPIFile struct {
	body, gzipped []byte
	etag          string
	err           error
}

// registerOpenAPIRoutes registers the API description on the root mux (it is
// public: it names no user data, only what the program can do). It is
// generated on the first request, when every route is registered.
func registerOpenAPIRoutes(root *routeTable, d Deps) {
	file := sync.OnceValue(func() openAPIFile {
		base := ""
		if d.Config != nil {
			base = d.Config.Server.BaseURL
		}
		spec, _ := buildOpenAPI(root.routes(), appVersion(d), base)
		body, err := marshalPlain(spec)
		if err != nil {
			return openAPIFile{err: err}
		}
		var gz bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&gz, gzip.BestCompression)
		_, _ = zw.Write(body)
		if err := zw.Close(); err != nil {
			return openAPIFile{err: err}
		}
		sum := sha256.Sum256(body)
		return openAPIFile{body: body, gzipped: gz.Bytes(), etag: hex.EncodeToString(sum[:8])}
	})
	lim := newIPLimiter(openAPIPerMin, time.Minute)
	root.handle("GET /api/v1/openapi.json", ResMeta, Public, rateLimited(d, lim, handleOpenAPI(d, file)),
		doc("Get this API description", returns(json.RawMessage{}), detail("The OpenAPI 3.1 document of this instance and version.")))
}

// GET /api/v1/openapi.json: no session needed; revalidated with an ETag.
func handleOpenAPI(d Deps, file func() openAPIFile) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f := file()
		if f.err != nil {
			internalError(w, r, d, "generate openapi.json", f.err)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "application/json; charset=utf-8")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-cache")
		h.Set("Vary", "Accept-Encoding")
		body, etag := f.body, `"`+f.etag+`"`
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			h.Set("Content-Encoding", "gzip")
			body, etag = f.gzipped, `"`+f.etag+`-gz"`
		}
		h.Set("ETag", etag)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	}
}
