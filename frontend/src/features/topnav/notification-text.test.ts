import { describe, expect, it } from "vitest";
import { notificationParts, notificationVerb } from "./notification-text";

describe("notificationVerb", () => {
  it("words each kind", () => {
    expect(notificationVerb("mention")).toBe("mentioned you in");
    expect(notificationVerb("change")).toBe("edited");
    expect(notificationVerb("flagged")).toBe("saved flagged content in");
    expect(notificationVerb("webhook_disabled")).toBe("switched off the webhook");
  });
});

describe("notificationParts", () => {
  it("names the note and who, or the webhook", () => {
    const actor = { id: 2, username: "alice", display_name: "" };
    const document = { id: 1, title: "Plan" };
    expect(notificationParts({ actor, document, webhook: null })).toEqual({
      who: "alice",
      title: "Plan",
    });
    expect(
      notificationParts({ actor: null, document: { id: 1, title: "" }, webhook: null }),
    ).toEqual({ who: "A deleted user", title: "Untitled" });
    const webhook = { id: 3, name: "Chat bot", instance: false };
    expect(notificationParts({ actor: null, document: null, webhook })).toEqual({
      who: "bedocu",
      title: "Chat bot",
    });
  });
});
