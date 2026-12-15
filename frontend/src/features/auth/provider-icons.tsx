// Provider marks for sign-in buttons and lists, inline SVG (no external
// image or script: CSP). lucide has no brand icons. Imported by the login
// page, so icons come by subpath (see build/chunks.ts).
import KeyRoundIcon from "lucide-react/icons/key-round";
import KeySquareIcon from "lucide-react/icons/key-square";

/** Google's "G" mark. */
export function GoogleMark({ className = "size-4" }: { className?: string }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 48 48" className={className}>
      <path
        fill="#FFC107"
        d="M43.6 20.5H42V20H24v8h11.3C33.7 32.7 29.2 36 24 36c-6.6 0-12-5.4-12-12s5.4-12 12-12c3.1 0 5.8 1.2 7.9 3.1l5.7-5.7C34 6.1 29.3 4 24 4 12.9 4 4 12.9 4 24s8.9 20 20 20 20-8.9 20-20c0-1.3-.1-2.4-.4-3.5z"
      />
      <path
        fill="#FF3D00"
        d="M6.3 14.7l6.6 4.8C14.7 15.1 19 12 24 12c3.1 0 5.8 1.2 7.9 3.1l5.7-5.7C34 6.1 29.3 4 24 4 16.3 4 9.7 8.3 6.3 14.7z"
      />
      <path
        fill="#4CAF50"
        d="M24 44c5.2 0 9.9-2 13.4-5.2l-6.2-5.2C29.2 35.1 26.7 36 24 36c-5.2 0-9.6-3.3-11.3-7.9l-6.5 5C9.5 39.6 16.2 44 24 44z"
      />
      <path
        fill="#1976D2"
        d="M43.6 20.5H42V20H24v8h11.3c-.8 2.2-2.2 4.2-4.1 5.6l6.2 5.2C37 39.2 44 34 44 24c0-1.3-.1-2.4-.4-3.5z"
      />
    </svg>
  );
}

/** GitHub's Octocat mark, in the current text colour. */
export function GitHubMark({ className = "size-4" }: { className?: string }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 24 24" className={className} fill="currentColor">
      <path d="M12 .3a12 12 0 0 0-3.8 23.4c.6.1.8-.3.8-.6v-2c-3.3.7-4-1.6-4-1.6-.6-1.4-1.4-1.8-1.4-1.8-1-.7.1-.7.1-.7 1.2.1 1.8 1.2 1.8 1.2 1 1.8 2.8 1.3 3.5 1 .1-.8.4-1.3.8-1.6-2.7-.3-5.5-1.3-5.5-5.9 0-1.3.5-2.4 1.2-3.2-.1-.3-.5-1.5.1-3.2 0 0 1-.3 3.3 1.2a11.5 11.5 0 0 1 6 0C17.3 4.6 18.3 5 18.3 5c.7 1.7.2 2.9.1 3.2.8.8 1.2 1.9 1.2 3.2 0 4.6-2.8 5.6-5.5 5.9.5.4.9 1.1.9 2.2v3.3c0 .3.2.7.8.6A12 12 0 0 0 12 .3" />
    </svg>
  );
}

/** GitLab's tanuki, simplified. */
export function GitLabMark({ className = "size-4" }: { className?: string }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 24 24" className={className}>
      <path fill="#E24329" d="M12 22 16.4 8.4H7.6z" />
      <path fill="#FC6D26" d="M12 22 7.6 8.4H1.5zM12 22l4.4-13.6h6.1z" />
      <path
        fill="#FCA326"
        d="M1.5 8.4.2 12.5a.9.9 0 0 0 .3 1L12 22zM22.5 8.4l1.3 4.1a.9.9 0 0 1-.3 1L12 22z"
      />
      <path
        fill="#E24329"
        d="M1.5 8.4h6.1L5 1.7a.4.4 0 0 0-.8 0zM22.5 8.4h-6.1L19 1.7a.4.4 0 0 1 .8 0z"
      />
    </svg>
  );
}

/** The mark of an SSO provider's template; OpenID Connect a square key, custom (or unknown) a round one. */
export function ProviderIcon({
  template,
  className = "size-4",
}: {
  template: string | undefined;
  className?: string;
}) {
  switch (template) {
    case "google":
      return <GoogleMark className={className} />;
    case "github":
      return <GitHubMark className={className} />;
    case "gitlab":
      return <GitLabMark className={className} />;
    case "oidc":
      return <KeySquareIcon aria-hidden="true" className={className} />;
    default:
      return <KeyRoundIcon aria-hidden="true" className={className} />;
  }
}
