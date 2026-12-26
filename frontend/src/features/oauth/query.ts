// The query of the OAuth consent page (no React: tested on its own). Loaded
// with the route tree, so it imports nothing.

/**
 * The router parses search values as JSON and writes them back its own way
 * (state=1e3 becomes 1000), but the app must get its parameters back exactly.
 * So the page moves the query it was opened with into one opaque parameter,
 * ?params=<base64url>, which also survives the login page's ?redirect=.
 */
export function encodeQuery(query: string): string {
  return btoa(query).replaceAll("+", "-").replaceAll("/", "_").replaceAll("=", "");
}

/** The query encodeQuery packed; "" when it is damaged. */
export function decodeQuery(params: string): string {
  try {
    return atob(params.replaceAll("-", "+").replaceAll("_", "/"));
  } catch {
    return "";
  }
}

const PATH = "/oauth/authorize";

// The query of a cold visit, read before the router rewrites the address
// (this module is loaded with the routes, before the router exists).
const coldQuery =
  typeof window !== "undefined" && window.location.pathname === PATH
    ? window.location.search.slice(1)
    : "";

/** The authorization request as the app sent it; searchStr is the router's copy. */
export function requestQuery(searchStr: string): string {
  return coldQuery || searchStr.replace(/^\?/, "");
}

/** The consent page of a request, as a path (for ?redirect=). */
export function authorizePath(params: string): string {
  return `${PATH}?params=${params}`;
}
