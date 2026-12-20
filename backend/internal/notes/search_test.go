package notes

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/dbtest"
	"github.com/vukilis/bedocu/internal/db/gen"
)

func TestFTSQuery(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"  \t ", ""},
		{"api", `"api"*`},
		{"API docs", `"API"* "docs"*`},
		{`"quoted" OR (x) NEAR*`, `"quoted"* "OR"* "x"* "NEAR"*`},
		{"Đorđe", `"Dorde"*`},
		{"ćevapčići", `"ćevapčići"*`}, // unicode61 strips č/ć itself
		{"foo_bar-baz.qux", `"foo"* "bar"* "baz"* "qux"*`},
		{"a b c d e f g h i j", `"a"* "b"* "c"* "d"* "e"* "f"* "g"* "h"*`},
		{"--- ***", ""},
	}
	for _, tt := range tests {
		if got := FTSQuery(tt.in); got != tt.want {
			t.Errorf("FTSQuery(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	long := strings.Repeat("x", 100)
	if got := FTSQuery(long); got != `"`+strings.Repeat("x", maxSearchTermLen)+`"*` {
		t.Errorf("long term not truncated: %q", got)
	}
}

func TestSnippetHelpers(t *testing.T) {
	// restoreSnippet maps the folded excerpt back to the original runes.
	orig := "Uvod.\nIzmeđu nas: Đorđe i medu.\n"
	snip := "\x01nas: \x02Dorde\x03 i \x02medu\x03.\x01"
	got := restoreSnippet(snip, orig)
	if want := "\x01nas: \x02Đorđe\x03 i \x02medu\x03.\x01"; got != want {
		t.Fatalf("restoreSnippet = %q, want %q", got, want)
	}
	// No đ in the original: unchanged; excerpt not found: unchanged.
	if got := restoreSnippet("\x02medu\x03", "medu"); got != "\x02medu\x03" {
		t.Fatalf("plain: %q", got)
	}
	if got := restoreSnippet("\x02xyz\x03", "đ abc"); got != "\x02xyz\x03" {
		t.Fatalf("not found: %q", got)
	}

	parts := splitSnippet("  \x01a\n\n  b \x02hit\x03 c\x01 ")
	want := []SnippetPart{{"…a b ", false}, {"hit", true}, {" c…", false}}
	if p := splitSnippet(" \x02hit\x03 "); !slices.Equal(p, []SnippetPart{{"hit", true}}) {
		t.Fatalf("trim: %+v", p)
	}
	if !slices.Equal(parts, want) {
		t.Fatalf("splitSnippet = %+v", parts)
	}
	if p := splitSnippet(""); p == nil || len(p) != 0 {
		t.Fatalf("empty = %#v", p)
	}
}

func titles(hits []SearchHit) []string {
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.Title
	}
	return out
}

func TestSearch(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, _ := e.svc.CreateProject(ctx, e.user, "Beleške")
	other, _ := e.svc.CreateProject(ctx, e.admin, "Admin stuff")
	mk := func(catID int64, title, content string) Document {
		t.Helper()
		d, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: catID}, Title: title, Content: content})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	food := mk(cat.ID, "Hrana", "Volim ćevapčiće i pljeskavicu.\n\nIzmeđu ostalog i šljivovicu.")
	djordje := mk(cat.ID, "Đorđe", "Rođendan je u subotu.")
	api := mk(cat.ID, "API documentation", "Endpoints and docs.")
	apiBody := mk(cat.ID, "Endpoints", "The api is documented elsewhere. api api api.")
	secret := mk(other.ID, "Secret API", "admin only api")

	search := func(q string, cats ...int64) []SearchHit {
		t.Helper()
		if len(cats) == 0 {
			cats = []int64{cat.ID}
		}
		hits, _, err := e.svc.Search(ctx, SearchInput{Query: q, ProjectIDs: cats})
		if err != nil {
			t.Fatalf("search %q: %v", q, err)
		}
		return hits
	}
	ids := func(hits []SearchHit) []int64 {
		out := make([]int64, len(hits))
		for i, h := range hits {
			out[i] = h.ID
		}
		return out
	}

	// Serbian Latin diacritics are optional in both directions, đ included.
	for _, q := range []string{"cevapcice", "ćevapčiće", "CEVAP", "sljivovicu", "šljiv", "izmedu", "između", "IZMEĐU"} {
		if got := ids(search(q)); !slices.Equal(got, []int64{food.ID}) {
			t.Errorf("%q → %v, want [%d]", q, got, food.ID)
		}
	}
	for _, q := range []string{"dorde", "Đorđe", "đorđe", "dor", "rodendan", "rođendan"} {
		if got := ids(search(q)); !slices.Equal(got, []int64{djordje.ID}) {
			t.Errorf("%q → %v, want [%d]", q, got, djordje.ID)
		}
	}

	// Title weighs more than content; all words must match (prefixes).
	if got := ids(search("api")); !slices.Equal(got, []int64{api.ID, apiBody.ID}) {
		t.Fatalf("api → %v %v", got, titles(search("api")))
	}
	if got := ids(search("api doc")); !slices.Equal(got, []int64{api.ID, apiBody.ID}) {
		t.Fatalf("api doc → %v", got)
	}
	if got := ids(search("api nothing")); len(got) != 0 {
		t.Fatalf("api nothing → %v", got)
	}

	// Permission filter is part of the query: other projects never show.
	if got := ids(search("secret")); len(got) != 0 {
		t.Fatalf("hidden project leaked: %v", got)
	}
	if got := ids(search("secret", cat.ID, other.ID)); !slices.Equal(got, []int64{secret.ID}) {
		t.Fatalf("with access: %v", got)
	}
	if hits, _, _ := e.svc.Search(ctx, SearchInput{Query: "api"}); len(hits) != 0 {
		t.Fatalf("no projects: %v", hits)
	}

	// Snippets: hits marked, original spelling restored (folded in the index).
	h := search("izmedu")[0]
	var matched []string
	for _, p := range h.Snippet {
		if p.Match {
			matched = append(matched, p.Text)
		}
	}
	if !slices.Equal(matched, []string{"Između"}) || h.ProjectName != "Beleške" {
		t.Fatalf("snippet = %+v", h)
	}

	// Pagination: cursor walks the ranked list.
	page1, next, err := e.svc.Search(ctx, SearchInput{Query: "api", ProjectIDs: []int64{cat.ID, other.ID}, Limit: 2})
	if err != nil || len(page1) != 2 || next == "" {
		t.Fatalf("page1 = %v %q %v", ids(page1), next, err)
	}
	page2, next2, err := e.svc.Search(ctx, SearchInput{Query: "api", ProjectIDs: []int64{cat.ID, other.ID}, Limit: 2, Cursor: next})
	if err != nil || len(page2) != 1 || next2 != "" || slices.Contains(ids(page1), page2[0].ID) {
		t.Fatalf("page2 = %v %q %v", ids(page2), next2, err)
	}
	var inv *InvalidError
	if _, _, err := e.svc.Search(ctx, SearchInput{Query: "api", ProjectIDs: []int64{cat.ID}, Cursor: "!!"}); !errors.As(err, &inv) {
		t.Fatalf("bad cursor err = %v", err)
	}

	// Update re-indexes title and content; rename too.
	if _, err := e.svc.UpdateDocument(ctx, e.user, djordje.ID, djordje.Version, UpdateInput{
		Title: "Slava", Content: "Krsna slava kod Petra.",
	}); err != nil {
		t.Fatal(err)
	}
	if got := ids(search("dorde")); len(got) != 0 {
		t.Fatalf("old text still indexed: %v", got)
	}
	if got := ids(search("krsna")); !slices.Equal(got, []int64{djordje.ID}) {
		t.Fatalf("new text: %v", got)
	}

	// Archive removes it from the index.
	if err := e.svc.ArchiveDocument(ctx, e.user, food.ID); err != nil {
		t.Fatal(err)
	}
	if got := ids(search("cevap")); len(got) != 0 {
		t.Fatalf("archived doc found: %v", got)
	}
	if n := e.ftsRows(t); n != 4 {
		t.Fatalf("fts rows = %d, want 4", n)
	}

	// Restore puts it back; purge (after archiving again) drops it for good.
	if _, err := e.svc.RestoreDocument(ctx, e.user, food.ID); err != nil {
		t.Fatal(err)
	}
	if got := ids(search("cevap")); !slices.Equal(got, []int64{food.ID}) {
		t.Fatalf("restored doc: %v", got)
	}
	if err := e.svc.ArchiveDocument(ctx, e.user, food.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.PurgeDocument(ctx, food.ID); err != nil {
		t.Fatal(err)
	}
	if got := ids(search("cevap")); len(got) != 0 || e.ftsRows(t) != 4 {
		t.Fatalf("purged doc: %v", got)
	}
}

func TestSearchPlainText(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, _ := e.svc.CreateProject(ctx, e.user, "Docs")
	d, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "Setup",
		Content: "## Instalacija\n\nPogledaj **uputstvo** [ovde](https://hidden-host.example/path) i `između`.\n\n![shema](../_attachments/x-diagram.png)"})
	if err != nil {
		t.Fatal(err)
	}
	search := func(q string) []SearchHit {
		t.Helper()
		hits, _, err := e.svc.Search(ctx, SearchInput{Query: q, ProjectIDs: []int64{cat.ID}})
		if err != nil {
			t.Fatal(err)
		}
		return hits
	}
	// Link and image targets are not indexed; their text is.
	for _, q := range []string{"hidden", "example", "diagram", "attachments"} {
		if hits := search(q); len(hits) != 0 {
			t.Errorf("%q matched a link target", q)
		}
	}
	for _, q := range []string{"ovde", "shema", "uputstvo izmedu"} {
		if hits := search(q); len(hits) != 1 || hits[0].ID != d.ID {
			t.Errorf("%q → %v", q, titles(hits))
		}
	}
	// The excerpt is readable text in the original spelling.
	var b strings.Builder
	for _, p := range search("uputstvo izmedu")[0].Snippet {
		b.WriteString(p.Text)
	}
	if got := strings.TrimSpace(b.String()); got != "Instalacija Pogledaj uputstvo ovde i između . shema" {
		t.Fatalf("snippet = %q", got)
	}
}

func (e *env) ftsRows(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.d.Reader().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM documents_fts").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSearchReconcile(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, _ := e.svc.CreateProject(ctx, e.user, "Ideas")
	kept, _ := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "Kept", Content: "alpha"})
	if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "Edited", Content: "beta"}); err != nil {
		t.Fatal(err)
	}
	gone, _ := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: Location{ProjectID: cat.ID}, Title: "Gone", Content: "gamma"})

	// Outside the app: a new file, an edited file, a deleted file, and a
	// lost index entry (e.g. a DB from before migration 00004).
	writeFile(t, filepath.Join(e.root, "ideas", "new.md"), "# Hand made\ndelta")
	e.tick(time.Second)
	writeFile(t, filepath.Join(e.root, "ideas", "edited.md"), "beta changed epsilon")
	if err := e.svc.store.Remove(gone.Path); err != nil {
		t.Fatal(err)
	}
	if err := FTSRemove(ctx, e.d.Writer(), kept.ID); err != nil {
		t.Fatal(err)
	}

	st, err := e.svc.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Indexed != 1 || st.ChangedOnDisk != 1 || st.MarkedMissing != 1 || st.SearchIndexed != 1 || st.SearchRemoved != 1 {
		t.Fatalf("stats = %+v", st)
	}
	find := func(q string) []string {
		t.Helper()
		hits, _, err := e.svc.Search(ctx, SearchInput{Query: q, ProjectIDs: []int64{cat.ID}})
		if err != nil {
			t.Fatal(err)
		}
		return titles(hits)
	}
	for q, want := range map[string][]string{
		"alpha": {"Kept"}, "delta": {"Hand made"}, "epsilon": {"Edited"}, "gamma": nil,
	} {
		if got := find(q); !slices.Equal(got, want) {
			t.Errorf("%s → %v, want %v", q, got, want)
		}
	}

	// Idempotent: a second run changes nothing.
	st, err = e.svc.Reconcile(ctx)
	if err != nil || st.SearchIndexed != 0 || st.SearchRemoved != 0 {
		t.Fatalf("second run: %+v %v", st, err)
	}
}

// BenchmarkSearch10k measures one search page over 10,000 documents
// (AGENTS.md target: under 50 ms). Rows and index entries are inserted
// directly; files exist so snippet unfolding reads them like in production.
func BenchmarkSearch10k(b *testing.B) {
	e := newEnv(b)
	ctx := context.Background()
	cat, err := e.svc.CreateProject(ctx, e.user, "Bench")
	if err != nil {
		b.Fatal(err)
	}
	words := strings.Fields("api server klijent baza podataka između đak čvor šema ruta kontroler model " +
		"pregled izveštaj korisnik uloga dozvola kategorija dokument verzija arhiva prilog pretraga indeks " +
		"brzina keš red poruka događaj zapis greška upozorenje informacija sesija lozinka token")
	const n = 10_000
	err = e.d.WithRawTx(ctx, func(tx *db.Tx, q gen.Querier) error {
		for i := range n {
			var body strings.Builder
			for j := range 300 {
				body.WriteString(words[(i*7+j*13+j*j)%len(words)])
				body.WriteByte(' ')
			}
			title := fmt.Sprintf("%s %s %d", words[i%len(words)], words[(i/7)%len(words)], i)
			slug := fmt.Sprintf("doc-%d", i)
			rel := "bench/" + slug + ".md"
			if _, err := e.svc.store.WriteAtomic(rel, []byte(body.String())); err != nil {
				return err
			}
			id, err := q.CreateDocument(ctx, gen.CreateDocumentParams{
				ProjectID: cat.ID, Slug: slug, Title: title, Type: "documentation", Path: rel, Now: 1, ContentHash: "x",
			})
			if err != nil {
				return err
			}
			if err := FTSIndex(ctx, tx, id, title, body.String()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
	// From "matches every document" (api, ka*) to "matches nothing".
	for _, q := range []string{"api", "ka", "izveštaj korisnik", "dogadaj", "pretraga indeks verzija", "bench 9999", "zzz"} {
		b.Run(q, func(b *testing.B) {
			for b.Loop() {
				if _, _, err := e.svc.Search(ctx, SearchInput{Query: q, ProjectIDs: []int64{cat.ID}, Limit: 20}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestSearchCollections: hits of notes at a collection root and in a
// folder carry the collection and the dir; project-root hits have neither.
// The collection filter narrows the results but never widens access.
func TestSearchCollections(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p, _ := e.svc.CreateProject(ctx, e.user, "Docs")
	other, _ := e.svc.CreateProject(ctx, e.admin, "Admin")
	api := e.coll(t, p, "api-docs")
	guides := e.coll(t, p, "guides")
	hidden := e.coll(t, other, "api-docs")
	for _, d := range []struct {
		loc   Location
		title string
	}{
		{at(p.ID, nil, ""), "Root walrus"},
		{at(p.ID, api, ""), "Collection walrus"},
		{at(p.ID, api, "v2/beta"), "Folder walrus"},
		{at(p.ID, guides, ""), "Guide walrus"},
		{at(other.ID, hidden, ""), "Hidden walrus"},
	} {
		if _, err := e.svc.CreateDocument(ctx, e.user, CreateInput{Location: d.loc, Title: d.title, Content: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	type hit struct {
		title, coll, folder, dir string
		collID                   int64
	}
	for _, tc := range []struct {
		name     string
		projects []int64
		coll     *int64
		want     []hit
	}{
		{"all", []int64{p.ID}, nil, []hit{
			{"Collection walrus", "Api docs", "", "api-docs", *api},
			{"Folder walrus", "Api docs", "v2/beta", "api-docs/v2/beta", *api},
			{"Guide walrus", "Guides", "", "guides", *guides},
			{"Root walrus", "", "", "", 0},
		}},
		{"collection", []int64{p.ID}, api, []hit{
			{"Collection walrus", "Api docs", "", "api-docs", *api},
			{"Folder walrus", "Api docs", "v2/beta", "api-docs/v2/beta", *api},
		}},
		{"collection of an unreadable project", []int64{p.ID}, hidden, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits, _, err := e.svc.Search(ctx, SearchInput{Query: "walrus", ProjectIDs: tc.projects, CollectionID: tc.coll})
			if err != nil {
				t.Fatal(err)
			}
			var got []hit
			for _, h := range hits {
				var id int64
				if h.CollectionID != nil {
					id = *h.CollectionID
				}
				if h.ProjectID != p.ID || h.ProjectName != "Docs" {
					t.Fatalf("hit %+v", h)
				}
				got = append(got, hit{h.Title, h.CollectionName, h.Folder, h.Dir, id})
			}
			slices.SortFunc(got, func(a, b hit) int { return strings.Compare(a.title, b.title) })
			if !slices.Equal(got, tc.want) {
				t.Fatalf("hits = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestSearchCollectionFilterPlan: the collection, type and permission filters
// are checked on the row each match fetches by primary key; no table is
// scanned.
func TestSearchCollectionFilterPlan(t *testing.T) {
	dbtest.SkipUnlessSQLite(t) // EXPLAIN QUERY PLAN of the FTS5 query
	e := newEnv(t)
	rows, err := e.d.Reader().QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+searchSQL, `"x"*`, "[1]", 10, 0, 1, "install", 5, "linux", "linux/", "linux0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		if detail == "SCAN d" || strings.HasPrefix(detail, "SCAN d ") || strings.HasPrefix(detail, "SCAN documents ") {
			t.Fatalf("plan scans documents: %s", detail)
		}
		// The per-location permission fragment (?7) must use the primary
		// keys of user_roles, project_permissions and collection_permissions.
		if strings.HasPrefix(detail, "SCAN ") && !strings.HasPrefix(detail, "SCAN documents_fts") && !strings.HasPrefix(detail, "SCAN json_each") {
			t.Fatalf("plan scans a table: %s", detail)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
