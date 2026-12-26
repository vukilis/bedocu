// The frames of a rendered note. The HTML holds only inert cards
// (markdown.ts); EmbedHost puts the frame into a card when the user asks for
// it, or when it scrolls into view with the embeds_autoload preference. The
// framed address always comes out of matchEmbed, never out of the HTML.
import { type EmbedMatch, matchEmbed } from "./providers";

export interface EmbedSettings {
  /** Ids of the providers that are on. */
  enabled: readonly string[];
  /** Load frames when they scroll into view instead of on a click. */
  autoload: boolean;
}

const CARD = "figure.embed";

/** All attributes of an embed's frame. */
export function frameAttributes(m: EmbedMatch, title: string): Record<string, string> {
  return {
    src: m.src,
    title,
    // Same-origin means the provider's own origin (its cookies and storage), never ours.
    sandbox: "allow-scripts allow-same-origin allow-popups",
    allow: "fullscreen",
    referrerpolicy: m.needsOrigin ? "strict-origin" : "no-referrer",
    loading: "lazy",
  };
}

/** A block of a note for matchBlocks: its tag and the addresses of the embeds in it. */
export interface Block {
  tag: string;
  embeds: readonly string[];
}

/**
 * For each old block with a loaded frame, the index of the new block that
 * takes its place (same tag, one of the same embeds, in the same order), or
 * -1: the frame goes.
 */
export function matchBlocks(old: readonly Block[], next: readonly Block[]): number[] {
  let from = 0;
  return old.map((o) => {
    const at = next.findIndex(
      (n, i) => i >= from && n.tag === o.tag && o.embeds.some((e) => n.embeds.includes(e)),
    );
    if (at >= 0) from = at + 1;
    return at;
  });
}

/** What screen readers call the frame: the provider and what the card shows. */
function frameTitle(m: EmbedMatch, card: Element): string {
  return `${m.label}: ${card.querySelector(".embed-title")?.textContent ?? ""}`;
}

const hasFrame = (card: Element) => card.querySelector("iframe") !== null;

function block(el: Element, counts: (card: Element) => boolean): Block {
  const cards = el.matches(CARD) ? [el] : [...el.querySelectorAll(CARD)];
  return {
    tag: el.tagName,
    embeds: cards.filter(counts).map((c) => c.getAttribute("data-embed") ?? ""),
  };
}

function copyAttributes(to: Element, from: Element) {
  for (const { name } of [...to.attributes]) if (!from.hasAttribute(name)) to.removeAttribute(name);
  for (const { name, value } of [...from.attributes]) {
    if (to.getAttribute(name) !== value) to.setAttribute(name, value);
  }
}

/**
 * Replaces the children of live with those of next, except the blocks that
 * hold a loaded frame: those are updated where they are, because a frame
 * reloads when it is moved or put back.
 */
function patch(live: Element, next: ParentNode) {
  const old = [...live.children].filter((c) => block(c, hasFrame).embeds.length > 0);
  const fresh = [...next.children];
  const places = matchBlocks(
    old.map((c) => block(c, hasFrame)),
    fresh.map((c) => block(c, () => true)),
  );
  const kept = new Map<Node, Element>(); // new block → the live one that stays for it
  old.forEach((c, i) => {
    const to = fresh[places[i] ?? -1];
    if (to) kept.set(to, c);
  });
  const stay = new Set<Node>(kept.values());
  for (const n of [...live.childNodes]) if (!stay.has(n)) n.remove();
  let before: Node | null = live.firstChild;
  for (const n of [...next.childNodes]) {
    const mine = kept.get(n);
    if (!mine) {
      live.insertBefore(n, before);
      continue;
    }
    before = mine.nextSibling;
    const now = n as Element;
    copyAttributes(mine, now);
    if (!mine.matches(CARD)) patch(mine, now);
    else if (mine.firstElementChild && now.firstElementChild) {
      mine.firstElementChild.replaceWith(now.firstElementChild); // the header
    }
  }
}

/** Shows sanitized html in root. Frames of embeds that are still in the note keep running. */
export function setContent(root: Element, html: string) {
  if (!root.querySelector("iframe")) {
    root.innerHTML = html;
    return;
  }
  const next = document.createElement("template");
  next.innerHTML = html;
  patch(root, next.content);
}

/**
 * Whether a Content-Security-Policy lets src be framed. The violation event
 * names only the origin that was refused, which Google's providers share.
 */
export function frameAllowed(policy: string, src: string): boolean {
  const sources = /(?:^|;)\s*frame-src ([^;]*)/.exec(policy)?.[1]?.split(/\s+/) ?? [];
  return sources.some((s) => s.startsWith("https://") && src.startsWith(s));
}

/** Loads the embeds of one Preview. */
export class EmbedHost {
  private readonly root: HTMLElement;
  /** Framed addresses that were loaded here: a card that is drawn again loads by itself. */
  private readonly loaded = new Set<string>();
  /** Framed addresses the page's CSP refused. */
  private readonly blocked = new Set<string>();
  private settings: EmbedSettings = { enabled: [], autoload: false };
  private readonly observer: IntersectionObserver;
  /** Autoload waits this long (ms): an address being typed passes through others. */
  private wait = 0;

  constructor(root: HTMLElement) {
    this.root = root;
    this.observer = new IntersectionObserver((entries) => {
      for (const e of entries) {
        if (!e.isIntersecting || !(e.target instanceof HTMLElement)) continue;
        const card = e.target;
        this.observer.unobserve(card);
        if (this.wait === 0) this.load(card);
        else {
          window.setTimeout(() => {
            if (card.isConnected) this.load(card);
          }, this.wait);
        }
      }
    });
    document.addEventListener("securitypolicyviolation", this.onViolation);
  }

  dispose() {
    this.observer.disconnect();
    document.removeEventListener("securitypolicyviolation", this.onViolation);
  }

  /** Call after the content or the settings changed. */
  update(settings: EmbedSettings, wait: number) {
    this.settings = settings;
    this.wait = wait;
    this.observer.disconnect();
    const present = new Set<string>();
    for (const card of this.root.querySelectorAll<HTMLElement>(CARD)) {
      const m = this.match(card);
      if (!m) continue;
      present.add(m.src);
      const frame = card.querySelector("iframe");
      if (frame) {
        frame.title = frameTitle(m, card); // the options may have changed
        this.size(card, m);
      } else if (this.blocked.has(m.src)) this.showBlocked(card, m);
      else if (this.loaded.has(m.src)) this.load(card);
      else if (settings.autoload) {
        this.box(card, m); // keeps the room, so the text below doesn't jump
        this.observer.observe(card);
      } else card.querySelector(".embed-box")?.remove();
    }
    for (const src of this.loaded) if (!present.has(src)) this.loaded.delete(src);
  }

  /** Puts the frame into a card (Load button, autoload). */
  load(card: HTMLElement) {
    const m = this.match(card);
    if (!m || hasFrame(card)) return;
    this.loaded.add(m.src);
    // The Load button goes: its focus moves to the card, not to the page.
    if (card.querySelector(".embed-load") === document.activeElement) {
      card.focus({ preventScroll: true });
    }
    const frame = document.createElement("iframe");
    for (const [k, v] of Object.entries(frameAttributes(m, frameTitle(m, card)))) {
      frame.setAttribute(k, v);
    }
    const box = this.box(card, m);
    frame.addEventListener("load", () => box.querySelector("p")?.remove());
    box.append(frame);
  }

  private match(card: Element): EmbedMatch | null {
    const m = matchEmbed(card.getAttribute("data-embed") ?? "");
    return m && this.settings.enabled.includes(m.id) ? m : null;
  }

  /** The room for a frame, below the card's header. */
  private box(card: HTMLElement, m: EmbedMatch): HTMLElement {
    let box = card.querySelector<HTMLElement>(".embed-box");
    if (!box) {
      box = document.createElement("div");
      box.className = m.video ? "embed-box embed-video" : "embed-box";
      const p = document.createElement("p");
      p.textContent = "Loading…";
      box.append(p);
      card.append(box);
    }
    this.size(card, m);
    return box;
  }

  private size(card: HTMLElement, m: EmbedMatch) {
    const height = Number(card.dataset.height) || m.height;
    const box = card.querySelector<HTMLElement>(".embed-box");
    if (!box) return;
    box.style.height = height > 0 ? `${height}px` : "";
    box.classList.toggle("embed-ratio", height === 0);
  }

  /**
   * The page keeps the Content-Security-Policy it was opened with, so a
   * provider that was turned on since needs a reload.
   */
  private readonly onViolation = (e: SecurityPolicyViolationEvent) => {
    if (e.effectiveDirective !== "frame-src") return;
    for (const frame of this.root.querySelectorAll<HTMLIFrameElement>(`${CARD} iframe`)) {
      if (frameAllowed(e.originalPolicy, frame.src)) continue;
      const card = frame.closest<HTMLElement>(CARD);
      const m = card && this.match(card);
      if (!m) continue;
      this.blocked.add(m.src);
      this.loaded.delete(m.src);
      this.showBlocked(card, m);
    }
  };

  private showBlocked(card: HTMLElement, m: EmbedMatch) {
    const p = document.createElement("p");
    p.textContent = `${m.label} was turned on after this page was opened. Reload the page to see it here. `;
    const button = document.createElement("button");
    button.type = "button";
    button.textContent = "Reload page";
    button.addEventListener("click", () => window.location.reload());
    p.append(button);
    const box = document.createElement("div");
    box.className = "embed-box embed-blocked";
    box.append(p);
    card.querySelector(".embed-box")?.remove();
    card.append(box);
  }
}
