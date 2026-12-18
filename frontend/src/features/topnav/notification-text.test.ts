import { describe, expect, it } from "vitest";
import { notificationVerb } from "./notification-text";

describe("notificationVerb", () => {
  it("words each kind", () => {
    expect(notificationVerb("mention")).toBe("mentioned you in");
    expect(notificationVerb("change")).toBe("edited");
    expect(notificationVerb("flagged")).toBe("saved flagged content in");
  });
});
