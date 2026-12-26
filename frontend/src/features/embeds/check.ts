import type { matchEmbed, PROVIDERS } from "./providers";

/** providers.ts, as the preview chunk exports it. */
export interface EmbedRules {
  matchEmbed: typeof matchEmbed;
  PROVIDERS: typeof PROVIDERS;
}

/** The names of these providers as text: "YouTube, Vimeo or Figma". */
export function enabledLabels(rules: EmbedRules, enabled: readonly string[]): string {
  const names = rules.PROVIDERS.filter((p) => enabled.includes(p.id)).map((p) => p.label);
  const last = names.pop() ?? "";
  return names.length > 0 ? `${names.join(", ")} or ${last}` : last;
}

/** Why an address can't be embedded, "" when it can. */
export function checkEmbed(rules: EmbedRules, url: string, enabled: readonly string[]): string {
  const m = rules.matchEmbed(url);
  if (m && enabled.includes(m.id)) return "";
  const labels = enabledLabels(rules, enabled);
  if (m) return `${m.label} embeds are turned off here. You can embed ${labels}.`;
  if (!/^https:\/\//i.test(url)) return "The address has to start with https://.";
  return `This is not a page that can be embedded. Copy the address of a single video or document from ${labels}.`;
}
