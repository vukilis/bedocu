// Package embeds is the closed registry of embed providers (decided
// 2026-12-25, v9.0.0): which addresses of YouTube, Figma, Google Docs, ...
// may be shown inside a note, how the framed address is built from them and
// which sources the CSP's frame-src needs. No dependencies: config validates
// BEDOCU_EMBEDS against it, internal/embedproviders holds the switches.
//
// The frontend has the same rules (features/embeds/providers.ts);
// testdata/urls.json is read by the tests of both sides.
package embeds

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Provider ids (BEDOCU_EMBEDS, the embed_providers table, the API).
const (
	YouTube      = "youtube"
	Vimeo        = "vimeo"
	Loom         = "loom"
	Figma        = "figma"
	Drawio       = "drawio"
	GoogleDocs   = "googledocs"
	GoogleSheets = "googlesheets"
	GoogleSlides = "googleslides"
	CodePen      = "codepen"
)

// Provider is one site whose content notes can show.
type Provider struct {
	ID    string
	Label string
	// FrameSources are the CSP frame-src sources its frames need. The Google
	// ones carry a path: three providers share the host, and turning one on
	// must not allow the others.
	FrameSources []string
	// hosts are the exact hosts of addresses it accepts.
	hosts []string
	// build returns the framed address for a page address, "" when it is
	// none of the provider's shareable pages. Only parts that passed a
	// pattern end up in it, never the address as written.
	build func(a address) string
}

// all lists the providers in display order.
var all = []Provider{
	{
		ID: YouTube, Label: "YouTube",
		FrameSources: []string{"https://www.youtube-nocookie.com"},
		hosts:        []string{"www.youtube.com", "youtube.com", "m.youtube.com", "youtu.be", "www.youtube-nocookie.com"},
		build:        buildYouTube,
	},
	{
		ID: Vimeo, Label: "Vimeo",
		FrameSources: []string{"https://player.vimeo.com"},
		hosts:        []string{"vimeo.com", "www.vimeo.com", "player.vimeo.com"},
		build:        buildVimeo,
	},
	{
		ID: Loom, Label: "Loom",
		FrameSources: []string{"https://www.loom.com"},
		hosts:        []string{"www.loom.com", "loom.com"},
		build:        buildLoom,
	},
	{
		// embed.figma.com redirects the frame to www.figma.com, and
		// frame-src applies to redirects too.
		ID: Figma, Label: "Figma",
		FrameSources: []string{"https://embed.figma.com", "https://www.figma.com"},
		hosts:        []string{"www.figma.com", "figma.com", "embed.figma.com"},
		build:        buildFigma,
	},
	{
		ID: Drawio, Label: "diagrams.net",
		FrameSources: []string{"https://viewer.diagrams.net"},
		hosts:        []string{"app.diagrams.net", "viewer.diagrams.net"},
		build:        buildDrawio,
	},
	{
		ID: GoogleDocs, Label: "Google Docs",
		FrameSources: []string{"https://docs.google.com/document/"},
		hosts:        []string{"docs.google.com"},
		build:        buildGoogleDocs,
	},
	{
		ID: GoogleSheets, Label: "Google Sheets",
		FrameSources: []string{"https://docs.google.com/spreadsheets/"},
		hosts:        []string{"docs.google.com"},
		build:        buildGoogleSheets,
	},
	{
		ID: GoogleSlides, Label: "Google Slides",
		FrameSources: []string{"https://docs.google.com/presentation/"},
		hosts:        []string{"docs.google.com"},
		build:        buildGoogleSlides,
	},
	{
		ID: CodePen, Label: "CodePen",
		FrameSources: []string{"https://codepen.io"},
		hosts:        []string{"codepen.io"},
		build:        buildCodePen,
	},
}

// All returns the providers in display order.
func All() []Provider { return slices.Clone(all) }

// IDs returns the provider ids in display order.
func IDs() []string {
	out := make([]string, len(all))
	for i, p := range all {
		out[i] = p.ID
	}
	return out
}

// Get returns the provider with this id.
func Get(id string) (Provider, bool) {
	i := slices.IndexFunc(all, func(p Provider) bool { return p.ID == id })
	if i < 0 {
		return Provider{}, false
	}
	return all[i], true
}

// FrameSrc is the value of the CSP directive frame-src for the enabled
// providers: their sources without duplicates, 'none' when there are none.
func FrameSrc(enabled []string) string {
	var out []string
	for _, p := range all {
		if !slices.Contains(enabled, p.ID) {
			continue
		}
		for _, s := range p.FrameSources {
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	if len(out) == 0 {
		return "'none'"
	}
	return strings.Join(out, " ")
}

// Match returns the provider id and the framed address for a page address
// from a note, or ok = false when no provider accepts it.
func Match(raw string) (id, src string, ok bool) {
	a, ok := parseAddress(raw)
	if !ok {
		return "", "", false
	}
	for _, p := range all {
		if !slices.Contains(p.hosts, a.host) {
			continue
		}
		if src := p.build(a); src != "" {
			return p.ID, src, true
		}
	}
	return "", "", false
}

// maxAddress bounds an address. diagrams.net links carry the whole diagram.
const maxAddress = 32 << 10

// addressRe splits an address. The host has no room for a user, a password or a
// port, and quotes, angle brackets, backslashes, spaces and anything outside
// ASCII are refused. Go and TypeScript use this same expression instead of
// their URL parsers, which disagree on odd input.
var addressRe = regexp.MustCompile("^[hH][tT][tT][pP][sS]://([a-zA-Z0-9.-]+)(/[^?#\"<>`\\\\\\x00-\\x20\\x7f-\\x{10ffff}]*)?" +
	"(?:\\?([^#\"<>`\\\\\\x00-\\x20\\x7f-\\x{10ffff}]*))?(?:#([^\"<>`\\\\\\x00-\\x20\\x7f-\\x{10ffff}]*))?$")

// address is a split https:// address.
type address struct {
	host     string   // lower case
	segments []string // of the path, without empty ones
	query    string
	fragment string
}

func parseAddress(raw string) (address, bool) {
	if len(raw) > maxAddress {
		return address{}, false
	}
	m := addressRe.FindStringSubmatch(raw)
	if m == nil {
		return address{}, false
	}
	a := address{host: strings.ToLower(m[1]), query: m[3], fragment: m[4]}
	for s := range strings.SplitSeq(m[2], "/") {
		if s != "" {
			a.segments = append(a.segments, s)
		}
	}
	return a, true
}

// seg is the i-th path segment, "" past the end.
func (a address) seg(i int) string {
	if i < len(a.segments) {
		return a.segments[i]
	}
	return ""
}

// param is the first value of name in a query string, percent-decoded; ""
// when it is absent or doesn't match re.
func param(query, name string, re *regexp.Regexp) string {
	for kv := range strings.SplitSeq(query, "&") {
		k, v, _ := strings.Cut(kv, "=")
		if k != name {
			continue
		}
		if d, err := url.PathUnescape(v); err == nil && re.MatchString(d) {
			return d
		}
		return ""
	}
	return ""
}

// encode percent-encodes everything but A-Z a-z 0-9 - _ . ~.
func encode(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

var timeRe = regexp.MustCompile(`^(?:(\d{1,2})h)?(?:(\d{1,3})m)?(?:(\d{1,6})s?)?$`)

// seconds reads a start time ("90", "90s", "1h2m3s"); 0 when it is none.
func seconds(s string) int {
	m := timeRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n := 0
	for i, unit := range []int{3600, 60, 1} {
		v, _ := strconv.Atoi(m[i+1]) // digits or ""
		n += v * unit
	}
	return n
}

var (
	ytVideoRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	ytPlaylistRe = regexp.MustCompile(`^[A-Za-z0-9_-]{12,64}$`)
)

// https://developers.google.com/youtube/player_parameters
func buildYouTube(a address) string {
	const base = "https://www.youtube-nocookie.com/embed/"
	id := ""
	switch first := a.seg(0); {
	case a.host == "youtu.be":
		if len(a.segments) != 1 {
			return ""
		}
		id = first
	case first == "watch" && len(a.segments) == 1:
		id = param(a.query, "v", ytVideoRe)
	case first == "playlist" && len(a.segments) == 1, first == "embed" && a.seg(1) == "videoseries" && len(a.segments) == 2:
		if list := param(a.query, "list", ytPlaylistRe); list != "" {
			return base + "videoseries?list=" + list
		}
		return ""
	case (first == "embed" || first == "shorts" || first == "live") && len(a.segments) == 2:
		id = a.seg(1)
	}
	if !ytVideoRe.MatchString(id) {
		return ""
	}
	var q []string
	if list := param(a.query, "list", ytPlaylistRe); list != "" {
		q = append(q, "list="+list)
	}
	start := seconds(param(a.query, "t", timeRe))
	if start == 0 {
		start = seconds(param(a.query, "start", timeRe))
	}
	if start > 0 {
		q = append(q, "start="+strconv.Itoa(start))
	}
	return withQuery(base+id, q)
}

func withQuery(base string, q []string) string {
	if len(q) == 0 {
		return base
	}
	return base + "?" + strings.Join(q, "&")
}

var (
	vimeoIDRe   = regexp.MustCompile(`^[0-9]{5,12}$`)
	vimeoHashRe = regexp.MustCompile(`^[0-9a-f]{6,20}$`)
)

// The hash of an unlisted video comes first; dnt=1 asks the player not to
// track. https://help.vimeo.com/hc/en-us/articles/12426470858001
func buildVimeo(a address) string {
	s := a.segments
	id, hash := "", ""
	switch {
	case a.host == "player.vimeo.com":
		if len(s) == 2 && s[0] == "video" {
			id, hash = s[1], param(a.query, "h", vimeoHashRe)
		}
	case len(s) == 1:
		id, hash = s[0], param(a.query, "h", vimeoHashRe)
	case len(s) == 2 && vimeoIDRe.MatchString(s[0]):
		if !vimeoHashRe.MatchString(s[1]) {
			return ""
		}
		id, hash = s[0], s[1]
	case len(s) == 3 && s[0] == "channels":
		id = s[2]
	case len(s) == 4 && (s[0] == "groups" && s[2] == "videos" || (s[0] == "showcase" || s[0] == "album") && s[2] == "video"):
		id = s[3]
	}
	if !vimeoIDRe.MatchString(id) {
		return ""
	}
	src := "https://player.vimeo.com/video/" + id
	if hash != "" {
		src += "?h=" + hash + "&dnt=1"
	} else {
		src += "?dnt=1"
	}
	if t := seconds(param(a.fragment, "t", timeRe)); t > 0 {
		src += "#t=" + strconv.Itoa(t) + "s"
	}
	return src
}

// loomRe: the id, maybe after the video's title ("My-video-<id>").
var loomRe = regexp.MustCompile(`^(?:[A-Za-z0-9_-]+-)?([0-9a-f]{32})$`)

// https://support.atlassian.com/loom/docs/embed-your-video-into-a-webpage/
func buildLoom(a address) string {
	if len(a.segments) != 2 || (a.seg(0) != "share" && a.seg(0) != "embed") {
		return ""
	}
	m := loomRe.FindStringSubmatch(a.seg(1))
	if m == nil {
		return ""
	}
	src := "https://www.loom.com/embed/" + m[1]
	if t := seconds(param(a.query, "t", timeRe)); t > 0 {
		src += "?t=" + strconv.Itoa(t) + "s"
	}
	return src
}

var (
	figmaKeyRe  = regexp.MustCompile(`^[A-Za-z0-9]{10,64}$`)
	figmaNodeRe = regexp.MustCompile(`^[0-9]{1,12}[-:][0-9]{1,12}$`)
)

// embed-host is required. A branch address (/design/<key>/branch/...) is
// refused: Figma documents no embed for it, and the key alone would show the
// main file. https://developers.figma.com/docs/embeds/embed-figma-file
func buildFigma(a address) string {
	kind := a.seg(0)
	switch kind {
	case "file": // the old name of design
		kind = "design"
	case "design", "board", "slides", "deck", "proto":
	default:
		return ""
	}
	if len(a.segments) < 2 || len(a.segments) > 3 || !figmaKeyRe.MatchString(a.seg(1)) {
		return ""
	}
	src := "https://embed.figma.com/" + kind + "/" + a.seg(1) + "?embed-host=bedocu"
	params := []string{"node-id"}
	if kind == "proto" {
		params = append(params, "starting-point-node-id")
	}
	for _, name := range params {
		if v := param(a.query, name, figmaNodeRe); v != "" {
			src += "&" + name + "=" + strings.Replace(v, ":", "-", 1)
		}
	}
	return src
}

var (
	drawioDriveRe = regexp.MustCompile(`^[A-Za-z0-9_-]{20,128}$`)
	drawioDataRe  = regexp.MustCompile(`^[A-Za-z0-9%_.~!*'()+/=-]+$`)
)

// The part after # names the diagram: G<Google Drive id>, U<address of a
// file> or R<the diagram itself>. It stays in the browser: the viewer reads
// it. https://www.drawio.com/docs/reference/supported-location-hash-properties/
func buildDrawio(a address) string {
	const base = "https://viewer.diagrams.net/?lightbox=1&nav=1&layers=1#"
	if len(a.segments) != 0 || len(a.fragment) < 2 {
		return ""
	}
	kind, rest := a.fragment[:1], a.fragment[1:]
	switch kind {
	case "G":
		if drawioDriveRe.MatchString(rest) {
			return base + "G" + rest
		}
	case "U":
		file, err := url.PathUnescape(rest)
		if err != nil {
			return ""
		}
		if _, ok := parseAddress(file); ok {
			return base + "U" + encode(file)
		}
	case "R":
		if drawioDataRe.MatchString(rest) {
			return base + "R" + rest
		}
	}
	return ""
}

var (
	googleIDRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{20,128}$`)
	googlePubRe = regexp.MustCompile(`^2PACX-[A-Za-z0-9_-]{20,200}$`)
	googleGidRe = regexp.MustCompile(`^[0-9]{1,12}$`)
	trueRe      = regexp.MustCompile(`^true$`)
)

// googleFile reads /<kind>/d/<id>/... (a file shared by link) or
// /<kind>/d/e/<published id>/... (File > Share > Publish to web), with an
// optional /u/<n> of a signed-in account.
func googleFile(a address, kind string) (id string, published bool) {
	s := a.segments
	if len(s) > 3 && s[1] == "u" && googleGidRe.MatchString(s[2]) {
		s = append([]string{s[0]}, s[3:]...)
	}
	if len(s) < 3 || s[0] != kind || s[1] != "d" {
		return "", false
	}
	if s[2] == "e" {
		if len(s) > 3 && googlePubRe.MatchString(s[3]) {
			return s[3], true
		}
		return "", false
	}
	if googleIDRe.MatchString(s[2]) {
		return s[2], false
	}
	return "", false
}

// https://support.google.com/docs/answer/183965 (this and the next two)
func buildGoogleDocs(a address) string {
	id, published := googleFile(a, "document")
	switch {
	case id == "":
		return ""
	case published:
		return "https://docs.google.com/document/d/e/" + id + "/pub?embedded=true"
	}
	return "https://docs.google.com/document/d/" + id + "/preview"
}

func buildGoogleSheets(a address) string {
	id, published := googleFile(a, "spreadsheets")
	if id == "" {
		return ""
	}
	gid := param(a.query, "gid", googleGidRe)
	if gid == "" {
		gid = param(a.fragment, "gid", googleGidRe)
	}
	if published {
		src := "https://docs.google.com/spreadsheets/d/e/" + id + "/pubhtml?widget=true&headers=false"
		if gid != "" {
			src += "&gid=" + gid
			if param(a.query, "single", trueRe) != "" {
				src += "&single=true"
			}
		}
		return src
	}
	src := "https://docs.google.com/spreadsheets/d/" + id + "/preview"
	if gid != "" {
		src += "#gid=" + gid // the preview reads the sheet from the fragment
	}
	return src
}

func buildGoogleSlides(a address) string {
	id, published := googleFile(a, "presentation")
	switch {
	case id == "":
		return ""
	case published:
		return "https://docs.google.com/presentation/d/e/" + id + "/embed"
	}
	return "https://docs.google.com/presentation/d/" + id + "/embed"
}

var (
	penUserRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	penSlugRe = regexp.MustCompile(`^[A-Za-z0-9]{4,64}$`)
)

// /<user>/pen/<slug> or /team/<team>/pen/<slug>; the embed swaps "pen" for
// "embed". https://blog.codepen.io/docs/embeds/
func buildCodePen(a address) string {
	s := a.segments
	prefix := ""
	if len(s) == 4 && s[0] == "team" {
		prefix, s = "team/", s[1:]
	}
	if len(s) != 3 || !penUserRe.MatchString(s[0]) || !slices.Contains([]string{"pen", "full", "details", "embed"}, s[1]) || !penSlugRe.MatchString(s[2]) {
		return ""
	}
	return "https://codepen.io/" + prefix + s[0] + "/embed/" + s[2] + "?default-tab=result"
}
