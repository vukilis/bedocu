package httpapi

import (
	"net/http"
	"strconv"
)

// Route documentation (v9.0.0): what openapi.go turns into GET
// /api/v1/openapi.json. Every route an API key can use carries a doc(...)
// next to its registration (TestOpenAPICoverage):
//
//	api.handleFunc("POST /api/v1/things", ResThings, Write, handleCreateThing(d),
//		doc("Create a thing", creates(ThingResponse{}), takes(CreateThingRequest{}), fails(CodeThingNameTaken)))
//
// The types given must be the ones the handler really writes and decodes:
// the tests check every answer they get against this description. What
// follows from the route itself is added by the generator: scopes, path
// parameters and the answers 400 (a body or a numeric parameter), 401, 403,
// 404 (a path parameter) and 429.

// routeDoc describes one route for API clients.
type routeDoc struct {
	Summary string
	Detail  string // Markdown
	// Status is the success status; Response a value of the type of its
	// JSON body (nil = none), Files the media types of a binary body.
	Status   int
	Response any
	Files    []string
	// Request is a value of the type of the JSON body; Upload describes the
	// "file" part of a multipart body; RawType and RawText a raw body.
	Request any
	Upload  string
	RawType string
	RawText string
	Params  []paramDoc
	// Errors are the error codes besides the ones every route has.
	Errors []string
}

// paramDoc is one parameter outside the body.
type paramDoc struct {
	In       string // query | header | path
	Name     string
	Type     string // integer | string | boolean
	Text     string
	Required bool
	Enum     string // like the enum struct tag (openapi_schema.go)
	Default  any    // nil = none
}

type docOpt func(*routeDoc)

// doc documents a route: summary is a short imperative line ("List projects").
func doc(summary string, opts ...docOpt) routeOpt {
	rd := &routeDoc{Summary: summary, Status: http.StatusOK}
	for _, o := range opts {
		o(rd)
	}
	return func(ri *routeInfo) { ri.Doc = rd }
}

// detail adds a longer description (Markdown): who may do it, side effects.
func detail(text string) docOpt { return func(rd *routeDoc) { rd.Detail = text } }

// returns: the answer is 200 with a JSON body of v's type.
func returns(v any) docOpt { return func(rd *routeDoc) { rd.Response = v } }

// creates: the answer is 201 with a JSON body of v's type.
func creates(v any) docOpt {
	return func(rd *routeDoc) { rd.Status, rd.Response = http.StatusCreated, v }
}

// returnsNothing: the answer is 204 without a body.
func returnsNothing() docOpt { return func(rd *routeDoc) { rd.Status = http.StatusNoContent } }

// returnsFile: the answer is 200 with a binary body of one of the media types.
func returnsFile(mediaTypes ...string) docOpt {
	return func(rd *routeDoc) { rd.Files = mediaTypes }
}

// takes: the request has a JSON body of v's type.
func takes(v any) docOpt { return func(rd *routeDoc) { rd.Request = v } }

// takesUpload: the request is multipart/form-data with one "file" part.
func takesUpload(text string) docOpt { return func(rd *routeDoc) { rd.Upload = text } }

// takesRaw: the request body is the file itself.
func takesRaw(mediaType, text string) docOpt {
	return func(rd *routeDoc) { rd.RawType, rd.RawText = mediaType, text }
}

// param adds any parameter; the helpers below cover the usual ones.
func param(p paramDoc) docOpt { return func(rd *routeDoc) { rd.Params = append(rd.Params, p) } }

// query adds an optional query parameter (typ integer | string | boolean).
func query(name, typ, text string) docOpt {
	return param(paramDoc{In: "query", Name: name, Type: typ, Text: text})
}

// needsQuery adds a required query parameter.
func needsQuery(name, typ, text string) docOpt {
	return param(paramDoc{In: "query", Name: name, Type: typ, Text: text, Required: true})
}

// queryOf adds an optional query parameter with a closed set of values
// (enum as in the struct tag: "a,b" or a named set "$name").
func queryOf(name, enum, text string) docOpt {
	return param(paramDoc{In: "query", Name: name, Type: "string", Text: text, Enum: enum})
}

// pathText describes a path parameter better than its generated text.
func pathText(name, text string) docOpt {
	return param(paramDoc{In: "path", Name: name, Text: text})
}

// limited adds the limit parameter.
func limited(def, most int) docOpt {
	return param(paramDoc{In: "query", Name: "limit", Type: "integer", Text: "Items per page, at most " + strconv.Itoa(most), Default: def})
}

// paged adds the cursor and limit parameters of a paginated list.
func paged(def, most int) docOpt {
	return func(rd *routeDoc) {
		query("cursor", "string", "The `next_cursor` of the previous page; leave it out for the first page")(rd)
		limited(def, most)(rd)
	}
}

// ofProject and ofType add the usual list filters.
func ofProject() docOpt { return query("project_id", "integer", "Only this project") }
func ofType() docOpt    { return queryOf("type", "$doctype", "Only documents of this type") }

// cacheable adds the v parameter of images whose URL changes with them.
func cacheable() docOpt {
	return query("v", "string", "Version of the image, part of the URL bedocu gives out: that answer may be cached for good")
}

// inRange adds the from and to parameters of a time range.
func inRange(add func(name, typ, text string) docOpt, days int) docOpt {
	return func(rd *routeDoc) {
		add("from", "integer", "Start of the range, unix time in milliseconds (inclusive)")(rd)
		add("to", "integer", "End of the range, unix time in milliseconds (exclusive), at most "+strconv.Itoa(days)+" days after `from`")(rd)
	}
}

// needsVersion: the request must send If-Match with the document's version.
func needsVersion() docOpt {
	return func(rd *routeDoc) {
		param(paramDoc{
			In: "header", Name: "If-Match", Type: "string", Required: true,
			Text: "The `version` of the document the change is based on, e.g. `3`",
		})(rd)
		fails(CodePreconditionRequired, CodeVersionConflict)(rd)
	}
}

// respectsLock: another editor's edit lock refuses the request.
func respectsLock() docOpt {
	return func(rd *routeDoc) {
		param(paramDoc{
			In: "header", Name: LockTokenHeader, Type: "string",
			Text: "The token of the edit lock you hold, if you took one (`PUT /api/v1/documents/{id}/lock`)",
		})(rd)
		fails(CodeDocumentLocked)(rd)
	}
}

// fails adds error codes (errorDocs) the route answers besides the usual ones.
func fails(codes ...string) docOpt {
	return func(rd *routeDoc) { rd.Errors = append(rd.Errors, codes...) }
}

// errorDoc explains an error code. Body is the JSON body when it has more
// than the error envelope.
type errorDoc struct {
	Status int
	Text   string
	Body   any
}

// errorDocs are the error codes fails can name.
var errorDocs = map[string]errorDoc{
	CodeBadRequest:             {Status: 400, Text: "A value is missing or invalid; the message says which"},
	CodeInvalidType:            {Status: 400, Text: "Unknown document type"},
	CodeInvalidLocation:        {Status: 400, Text: "The collection is not part of the project, or a folder has no collection"},
	CodeInvalidIcon:            {Status: 400, Text: "The icon is not up to 48 characters of a-z, 0-9 and -"},
	CodeInvalidColor:           {Status: 400, Text: "The colour is not in the palette"},
	CodeInvalidTag:             {Status: 400, Text: "The new name can't be a tag, or is the same tag"},
	CodeBuiltinRole:            {Status: 400, Text: "A built-in role can't be changed like this"},
	CodeRoleNotBound:           {Status: 400, Text: "The role has no access to the project yet"},
	CodeSubjectNotBound:        {Status: 400, Text: "The user or group has no access to the project yet"},
	CodeUnauthorized:           {Status: 401, Text: "The request has no API key or access token"},
	CodeInvalidToken:           {Status: 401, Text: "The API key or access token is unknown, expired or revoked"},
	CodeForbidden:              {Status: 403, Text: "The user can see it but has no permission to do this"},
	CodeInsufficientScope:      {Status: 403, Text: "The API key or access token lacks a scope this request needs"},
	CodePasswordChangeRequired: {Status: 403, Text: "The user must set a new password before their API keys and apps work again"},
	CodeViewOnly:               {Status: 403, Text: "The user can see that the document exists but not read it; the body also has its summary", Body: ViewOnlyBody{}},
	CodeInsightsDisabled:       {Status: 403, Text: "The user turned viewer insights off in their preferences"},
	CodeNotFound:               {Status: 404, Text: "It does not exist, or the user has no access to it"},
	CodeVersionConflict:        {Status: 409, Text: "The document changed since the version in `If-Match`; the body also has the current document", Body: VersionConflictBody{}},
	CodeProjectNameTaken:       {Status: 409, Text: "The user already has a project with this name"},
	CodeProjectNotEmpty:        {Status: 409, Text: "The project still has documents (archived ones count) or other files"},
	CodeCollectionNameTaken:    {Status: 409, Text: "The project already has a collection with this name"},
	CodeCollectionNotEmpty:     {Status: 409, Text: "The collection still has documents (archived ones count) or other files"},
	CodeFolderTaken:            {Status: 409, Text: "A folder with this name already exists there"},
	CodeTemplateNameTaken:      {Status: 409, Text: "A template with this name already exists there"},
	CodeShareExists:            {Status: 409, Text: "The document already has a public link"},
	CodeUsernameTaken:          {Status: 409, Text: "Another user has this username"},
	CodeEmailTaken:             {Status: 409, Text: "Another account uses this email"},
	CodePresentationActive:     {Status: 409, Text: "Someone is presenting the document already; the body also has their session", Body: PresentationActiveBody{}},
	CodeTooLarge:               {Status: 413, Text: "The file is over the upload limit"},
	CodeUnsupportedType:        {Status: 415, Text: "This type of file is not allowed"},
	CodeContentBlocked:         {Status: 422, Text: "An administrator's content rule forbids a text in it; the message names the text"},
	CodeDocumentLocked:         {Status: 423, Text: "Someone else is editing the document; the body also says who and until when", Body: LockedBody{}},
	CodePreconditionRequired:   {Status: 428, Text: "The `If-Match` header is missing"},
	CodeTooManyRequests:        {Status: 429, Text: "Too many requests; `Retry-After` says how many seconds to wait"},
}
