// Links to the bedocu project (About page, user menu → Help & about).

export const AUTHOR = "vukilis";
export const AUTHOR_URL = `https://github.com/${AUTHOR}`;
export const REPO_URL = `${AUTHOR_URL}/bedocu`;
export const RELEASES_URL = `${REPO_URL}/releases`;
export const ISSUES_URL = `${REPO_URL}/issues`;
export const DOCS_URL = `${REPO_URL}/blob/main/DOCUMENTATION.md`;

/** True for a stamped release version ("v1.2.3"), false for "dev" and friends. */
export function isReleaseVersion(v: string | undefined): v is string {
  return v !== undefined && /^v\d+\.\d+\.\d+$/.test(v);
}

/** The release notes of `version`, or the release list when it isn't a release. */
export function releaseUrl(version: string | undefined): string {
  return isReleaseVersion(version) ? `${RELEASES_URL}/tag/${version}` : RELEASES_URL;
}
