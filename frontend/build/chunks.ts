// Chunk groups (rolldown `output.codeSplitting.groups`, see vite.config.ts).
//
// Route-level code splitting alone gives the app shell ~25 tiny chunks (one
// per icon, UI primitive and helper), which costs round trips on slow links.
// chunkGroupName sorts every module into one of:
//   - "entry": modules the entry imports statically. Rolldown merges this
//     group into the entry chunk. Without it, once any group exists, rolldown
//     splits the code the entry shares with lazy chunks (React, the router,
//     the API client) into several small common chunks.
//   - "icons" / "ui": lucide icons; Radix primitives, shadcn components,
//     src/lib and src/components with their helpers (cn(), ...). Shared by
//     the lazy app routes, so one request each instead of dozens.
//   - nothing (automatic chunking): everything else, and whatever the light
//     routes (login, magic link, sign-in done, sign-up, QR approval, OAuth consent, public share page) import, so a cold visit there does
//     not download the shared groups (~50 KB the app shell needs).
//
// Reachability is read from the static module graph and stops at re-export
// barrels ("lucide-react", "radix-ui"), since every icon or primitive has the
// barrel as its only importer and tree-shaking is not visible here. So code in
// the entry or the light routes must import icons and primitives by subpath
// ("lucide-react/icons/info", "radix-ui/label"); otherwise what it uses lands
// in a group the route then has to load. The bundle budget (budget.ts)
// catches that for the entry.

/** The subset of rolldown's ModuleInfo this file reads. */
export interface ModuleGraphInfo {
  isEntry: boolean;
  importers: readonly string[]; // static importers only
}

export interface GraphContext {
  getModuleInfo(id: string): ModuleGraphInfo | null;
}

const SEP = String.raw`[\\/]`;
const NM = `${SEP}node_modules${SEP}`;

/** Shared chunk groups of the lazy routes, first match wins. */
export const CHUNK_GROUPS: readonly { name: string; test: RegExp }[] = [
  { name: "icons", test: new RegExp(`${NM}lucide-react${SEP}`) },
  {
    name: "ui",
    test: new RegExp(
      `${NM}(?:radix-ui|@radix-ui|@floating-ui|react-remove-scroll|react-remove-scroll-bar|` +
        "react-style-singleton|use-callback-ref|use-sidecar|aria-hidden|get-nonce|detect-node-es|" +
        `tslib|clsx|tailwind-merge|class-variance-authority)${SEP}` +
        `|${SEP}src${SEP}(?:components|lib)${SEP}`,
    ),
  },
];

const BARRELS = [
  new RegExp(`${NM}lucide-react${SEP}dist${SEP}esm${SEP}lucide-react\\.mjs$`),
  new RegExp(`${NM}radix-ui${SEP}dist${SEP}index\\.mjs$`),
];

/** Routes a visitor may open cold, before the app shell (split modules carry a ?query). */
const LIGHT_ROUTES = new RegExp(
  `${SEP}src${SEP}routes${SEP}(?:login|login_\\.magic|login_\\.done|signup|qr\\.\\$id|oauth\\.authorize|s${SEP}\\$token)\\.tsx(?:\\?|$)`,
);

type Root = (id: string, info: ModuleGraphInfo) => boolean;
const isEntry: Root = (_, info) => info.isEntry;
const isLightRoute: Root = (id) => LIGHT_ROUTES.test(id);

// Per chunking pass (the context object) and root kind, the memoized answers.
const reachCache = new WeakMap<GraphContext, Map<Root, Map<string, boolean>>>();

/**
 * Whether a module matching isRoot imports id statically, directly or not.
 * The walk goes up the static importers and stops at re-export barrels.
 */
export function reachedFrom(id: string, ctx: GraphContext, isRoot: Root): boolean {
  let byRoot = reachCache.get(ctx);
  if (!byRoot) {
    byRoot = new Map();
    reachCache.set(ctx, byRoot);
  }
  let memo = byRoot.get(isRoot);
  if (!memo) {
    memo = new Map();
    byRoot.set(isRoot, memo);
  }
  // A module on the current path is still being decided. A false answer that
  // depended on such a module (a cycle) is only final once the walk is back
  // at that module, so it is cached only when no open cycle was involved;
  // true is always final.
  const path = new Map<string, number>(); // module → depth on the current path
  const visit = (m: string): { hit: boolean; lowest: number } => {
    const known = memo.get(m);
    if (known !== undefined) return { hit: known, lowest: Number.POSITIVE_INFINITY };
    const depth = path.get(m);
    if (depth !== undefined) return { hit: false, lowest: depth };
    const info = ctx.getModuleInfo(m);
    if (!info || BARRELS.some((b) => b.test(m))) {
      memo.set(m, false);
      return { hit: false, lowest: Number.POSITIVE_INFINITY };
    }
    const here = path.size;
    path.set(m, here);
    let hit = isRoot(m, info);
    let lowest = Number.POSITIVE_INFINITY;
    for (const imp of info.importers) {
      if (hit) break;
      const r = visit(imp);
      hit = r.hit;
      lowest = Math.min(lowest, r.lowest);
    }
    path.delete(m);
    if (hit || lowest >= here) memo.set(m, hit);
    return { hit, lowest: hit ? Number.POSITIVE_INFINITY : lowest };
  };
  return visit(id).hit;
}

/** rolldown `output.codeSplitting.groups[].name`: the group, or null for automatic chunking. */
export function chunkGroupName(id: string, ctx: GraphContext): string | null {
  if (reachedFrom(id, ctx, isEntry)) return "entry";
  if (reachedFrom(id, ctx, isLightRoute)) return null;
  return CHUNK_GROUPS.find((g) => g.test.test(id))?.name ?? null;
}
