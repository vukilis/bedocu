// The closed registry of embed providers: which addresses may be shown
// inside a note and how the framed address is built from them. The same rules
// as in Go (backend/internal/embeds); backend/internal/embeds/testdata/urls.json
// is read by the tests of both sides.
//
// Part of the preview chunk (the public share page loads it too): code
// outside of it takes the rules from there, see EmbedButton.

export interface EmbedMatch {
  /** Provider id ("youtube"), as in BEDOCU_EMBEDS. */
  id: string;
  label: string;
  /** The framed address: built from checked parts, never the address as written. */
  src: string;
  /** A video player (black behind it), not a document (white). */
  video: boolean;
  /** The player refuses to run unless it is told this site's origin. */
  needsOrigin: boolean;
  /** Default height of the frame in px; 0 = 16:9. */
  height: number;
}

interface Provider extends Omit<EmbedMatch, "src"> {
  /** Exact hosts of the addresses it accepts. */
  hosts: readonly string[];
  /** The framed address, "" when the page is none of the provider's shareable ones. */
  build: (a: Address) => string;
}

/** A split https:// address. */
interface Address {
  /** Lower case. */
  host: string;
  /** Of the path, without empty ones. */
  segments: string[];
  query: string;
  fragment: string;
}

/** Bounds an address: diagrams.net links carry the whole diagram. */
const MAX_ADDRESS = 32 << 10;

// Splits an address. The host has no room for a user, a password or a port,
// and quotes, angle brackets, backslashes, spaces and anything outside ASCII
// are refused. Go uses this same expression: URL parsers disagree on odd input.
const ADDRESS_RE =
  // biome-ignore lint/suspicious/noControlCharactersInRegex: refuses them
  /^https:\/\/([a-z0-9.-]+)(\/[^?#"<>`\\\x00-\x20\x7f-\uffff]*)?(?:\?([^#"<>`\\\x00-\x20\x7f-\uffff]*))?(?:#([^"<>`\\\x00-\x20\x7f-\uffff]*))?$/i;

function parseAddress(raw: string): Address | null {
  const m = raw.length <= MAX_ADDRESS ? ADDRESS_RE.exec(raw) : null;
  if (!m) return null;
  return {
    host: (m[1] ?? "").toLowerCase(),
    segments: (m[2] ?? "").split("/").filter((s) => s !== ""),
    query: m[3] ?? "",
    fragment: m[4] ?? "",
  };
}

function decode(s: string): string | null {
  try {
    return decodeURIComponent(s);
  } catch {
    return null;
  }
}

/** Percent-encodes everything but A-Z a-z 0-9 - _ . ~. */
function encode(s: string): string {
  return encodeURIComponent(s).replace(
    /[!'()*]/g,
    (c) => `%${c.charCodeAt(0).toString(16).toUpperCase()}`,
  );
}

/** The first value of name in a query string, percent-decoded; "" when absent or not matching re. */
function param(query: string, name: string, re: RegExp): string {
  for (const kv of query.split("&")) {
    const eq = kv.indexOf("=");
    if ((eq < 0 ? kv : kv.slice(0, eq)) !== name) continue;
    const v = decode(eq < 0 ? "" : kv.slice(eq + 1));
    return v !== null && re.test(v) ? v : "";
  }
  return "";
}

const TIME_RE = /^(?:(\d{1,2})h)?(?:(\d{1,3})m)?(?:(\d{1,6})s?)?$/;

/** A start time ("90", "90s", "1h2m3s") in seconds; 0 when it is none. */
function seconds(s: string): number {
  const m = TIME_RE.exec(s);
  return m ? Number(m[1] ?? 0) * 3600 + Number(m[2] ?? 0) * 60 + Number(m[3] ?? 0) : 0;
}

const YT_VIDEO_RE = /^[A-Za-z0-9_-]{11}$/;
const YT_PLAYLIST_RE = /^[A-Za-z0-9_-]{12,64}$/;

// https://developers.google.com/youtube/player_parameters
function buildYouTube({ host, segments: s, query }: Address): string {
  const base = "https://www.youtube-nocookie.com/embed/";
  const [first = "", second = ""] = s;
  const list = param(query, "list", YT_PLAYLIST_RE);
  let id = "";
  if (host === "youtu.be") {
    if (s.length === 1) id = first;
  } else if (first === "watch" && s.length === 1) {
    id = param(query, "v", YT_VIDEO_RE);
  } else if (
    (first === "playlist" && s.length === 1) ||
    (first === "embed" && second === "videoseries" && s.length === 2)
  ) {
    return list && `${base}videoseries?list=${list}`;
  } else if ((first === "embed" || first === "shorts" || first === "live") && s.length === 2) {
    id = second;
  }
  if (!YT_VIDEO_RE.test(id)) return "";
  const start = seconds(param(query, "t", TIME_RE)) || seconds(param(query, "start", TIME_RE));
  const q = [list && `list=${list}`, start > 0 && `start=${start}`].filter(Boolean);
  return base + id + (q.length > 0 ? `?${q.join("&")}` : "");
}

const VIMEO_ID_RE = /^[0-9]{5,12}$/;
const VIMEO_HASH_RE = /^[0-9a-f]{6,20}$/;

// The hash of an unlisted video comes first; dnt=1 asks the player not to
// track. https://help.vimeo.com/hc/en-us/articles/12426470858001
function buildVimeo({ host, segments: s, query, fragment }: Address): string {
  const [a = "", b = "", c = "", d = ""] = s;
  let id = "";
  let hash = "";
  if (host === "player.vimeo.com") {
    if (s.length === 2 && a === "video") {
      id = b;
      hash = param(query, "h", VIMEO_HASH_RE);
    }
  } else if (s.length === 1) {
    id = a;
    hash = param(query, "h", VIMEO_HASH_RE);
  } else if (s.length === 2 && VIMEO_ID_RE.test(a)) {
    if (!VIMEO_HASH_RE.test(b)) return "";
    id = a;
    hash = b;
  } else if (s.length === 3 && a === "channels") {
    id = c;
  } else if (
    s.length === 4 &&
    ((a === "groups" && c === "videos") || ((a === "showcase" || a === "album") && c === "video"))
  ) {
    id = d;
  }
  if (!VIMEO_ID_RE.test(id)) return "";
  const t = seconds(param(fragment, "t", TIME_RE));
  const start = t > 0 ? `#t=${t}s` : "";
  return `https://player.vimeo.com/video/${id}?${hash && `h=${hash}&`}dnt=1${start}`;
}

/** The id, maybe after the video's title ("My-video-<id>"). */
const LOOM_RE = /^(?:[A-Za-z0-9_-]+-)?([0-9a-f]{32})$/;

// https://support.atlassian.com/loom/docs/embed-your-video-into-a-webpage/
function buildLoom({ segments: s, query }: Address): string {
  if (s.length !== 2 || (s[0] !== "share" && s[0] !== "embed")) return "";
  const id = LOOM_RE.exec(s[1] ?? "")?.[1];
  if (!id) return "";
  const t = seconds(param(query, "t", TIME_RE));
  return `https://www.loom.com/embed/${id}${t > 0 ? `?t=${t}s` : ""}`;
}

const FIGMA_KINDS = ["design", "board", "slides", "deck", "proto"];
const FIGMA_KEY_RE = /^[A-Za-z0-9]{10,64}$/;
const FIGMA_NODE_RE = /^[0-9]{1,12}[-:][0-9]{1,12}$/;

// embed-host is required. A branch address is refused: Figma documents no
// embed for it, and the key alone would show the main file.
// https://developers.figma.com/docs/embeds/embed-figma-file
function buildFigma({ segments: s, query }: Address): string {
  const kind = s[0] === "file" ? "design" : (s[0] ?? ""); // file: the old name of design
  const key = s[1] ?? "";
  if (!FIGMA_KINDS.includes(kind) || s.length > 3 || !FIGMA_KEY_RE.test(key)) return "";
  let src = `https://embed.figma.com/${kind}/${key}?embed-host=bedocu`;
  for (const name of kind === "proto" ? ["node-id", "starting-point-node-id"] : ["node-id"]) {
    const v = param(query, name, FIGMA_NODE_RE);
    if (v) src += `&${name}=${v.replace(":", "-")}`;
  }
  return src;
}

const DRAWIO_DRIVE_RE = /^[A-Za-z0-9_-]{20,128}$/;
const DRAWIO_DATA_RE = /^[A-Za-z0-9%_.~!*'()+/=-]+$/;

// The part after # names the diagram: G<Google Drive id>, U<address of a
// file> or R<the diagram itself>. It stays in the browser: the viewer reads
// it. https://www.drawio.com/docs/reference/supported-location-hash-properties/
function buildDrawio({ segments, fragment }: Address): string {
  const base = "https://viewer.diagrams.net/?lightbox=1&nav=1&layers=1#";
  if (segments.length > 0) return "";
  const rest = fragment.slice(1);
  switch (fragment.charAt(0)) {
    case "G":
      return DRAWIO_DRIVE_RE.test(rest) ? `${base}G${rest}` : "";
    case "U": {
      const file = decode(rest);
      return file && parseAddress(file) ? `${base}U${encode(file)}` : "";
    }
    case "R":
      return DRAWIO_DATA_RE.test(rest) ? `${base}R${rest}` : "";
    default:
      return "";
  }
}

const GOOGLE_ID_RE = /^[A-Za-z0-9_-]{20,128}$/;
const GOOGLE_PUB_RE = /^2PACX-[A-Za-z0-9_-]{20,200}$/;
const GOOGLE_GID_RE = /^[0-9]{1,12}$/;

/**
 * The file of /<kind>/d/<id>/... (shared by link) or
 * /<kind>/d/e/<published id>/... (File > Share > Publish to web), with an
 * optional /u/<n> of a signed-in account.
 */
function googleFile(a: Address, kind: string): { id: string; published: boolean } | null {
  let s = a.segments;
  if (s.length > 3 && s[1] === "u" && GOOGLE_GID_RE.test(s[2] ?? "")) {
    s = [s[0] ?? "", ...s.slice(3)];
  }
  if (s[0] !== kind || s[1] !== "d") return null;
  const published = s[2] === "e";
  const id = (published ? s[3] : s[2]) ?? "";
  return (published ? GOOGLE_PUB_RE : GOOGLE_ID_RE).test(id) ? { id, published } : null;
}

// https://support.google.com/docs/answer/183965 (this and the next two)
function buildGoogleDocs(a: Address): string {
  const f = googleFile(a, "document");
  if (!f) return "";
  const base = "https://docs.google.com/document/d/";
  return f.published ? `${base}e/${f.id}/pub?embedded=true` : `${base}${f.id}/preview`;
}

function buildGoogleSheets(a: Address): string {
  const f = googleFile(a, "spreadsheets");
  if (!f) return "";
  const base = "https://docs.google.com/spreadsheets/d/";
  const gid = param(a.query, "gid", GOOGLE_GID_RE) || param(a.fragment, "gid", GOOGLE_GID_RE);
  // The preview reads the sheet from the fragment.
  if (!f.published) return `${base}${f.id}/preview${gid && `#gid=${gid}`}`;
  const single = gid && param(a.query, "single", /^true$/) && "&single=true";
  return `${base}e/${f.id}/pubhtml?widget=true&headers=false${gid && `&gid=${gid}`}${single}`;
}

function buildGoogleSlides(a: Address): string {
  const f = googleFile(a, "presentation");
  return f ? `https://docs.google.com/presentation/d/${f.published ? "e/" : ""}${f.id}/embed` : "";
}

const PEN_USER_RE = /^[A-Za-z0-9_-]{1,64}$/;
const PEN_SLUG_RE = /^[A-Za-z0-9]{4,64}$/;

// /<user>/pen/<slug> or /team/<team>/pen/<slug>; the embed swaps "pen" for
// "embed". https://blog.codepen.io/docs/embeds/
function buildCodePen({ segments }: Address): string {
  const team = segments.length === 4 && segments[0] === "team";
  const s = team ? segments.slice(1) : segments;
  const [user = "", kind = "", slug = ""] = s;
  if (
    s.length !== 3 ||
    !PEN_USER_RE.test(user) ||
    !["pen", "full", "details", "embed"].includes(kind) ||
    !PEN_SLUG_RE.test(slug)
  ) {
    return "";
  }
  return `https://codepen.io/${team ? "team/" : ""}${user}/embed/${slug}?default-tab=result`;
}

const GOOGLE = ["docs.google.com"];

/** Every provider, in display order. */
export const PROVIDERS: readonly Provider[] = [
  {
    id: "youtube",
    label: "YouTube",
    video: true,
    needsOrigin: true,
    height: 0,
    hosts: [
      "www.youtube.com",
      "youtube.com",
      "m.youtube.com",
      "youtu.be",
      "www.youtube-nocookie.com",
    ],
    build: buildYouTube,
  },
  {
    id: "vimeo",
    label: "Vimeo",
    video: true,
    needsOrigin: true,
    height: 0,
    hosts: ["vimeo.com", "www.vimeo.com", "player.vimeo.com"],
    build: buildVimeo,
  },
  {
    id: "loom",
    label: "Loom",
    video: true,
    needsOrigin: false,
    height: 0,
    hosts: ["www.loom.com", "loom.com"],
    build: buildLoom,
  },
  {
    id: "figma",
    label: "Figma",
    video: false,
    needsOrigin: false,
    height: 480,
    hosts: ["www.figma.com", "figma.com", "embed.figma.com"],
    build: buildFigma,
  },
  {
    id: "drawio",
    label: "diagrams.net",
    video: false,
    needsOrigin: false,
    height: 480,
    hosts: ["app.diagrams.net", "viewer.diagrams.net"],
    build: buildDrawio,
  },
  {
    id: "googledocs",
    label: "Google Docs",
    video: false,
    needsOrigin: false,
    height: 600,
    hosts: GOOGLE,
    build: buildGoogleDocs,
  },
  {
    id: "googlesheets",
    label: "Google Sheets",
    video: false,
    needsOrigin: false,
    height: 480,
    hosts: GOOGLE,
    build: buildGoogleSheets,
  },
  {
    id: "googleslides",
    label: "Google Slides",
    video: false,
    needsOrigin: false,
    height: 0,
    hosts: GOOGLE,
    build: buildGoogleSlides,
  },
  {
    id: "codepen",
    label: "CodePen",
    video: false,
    needsOrigin: false,
    height: 420,
    hosts: ["codepen.io"],
    build: buildCodePen,
  },
];

/** The provider and the framed address of a page address, null when no provider accepts it. */
export function matchEmbed(raw: string): EmbedMatch | null {
  const a = parseAddress(raw);
  if (!a) return null;
  for (const { hosts, build, ...provider } of PROVIDERS) {
    const src = hosts.includes(a.host) ? build(a) : "";
    if (src) return { ...provider, src };
  }
  return null;
}
