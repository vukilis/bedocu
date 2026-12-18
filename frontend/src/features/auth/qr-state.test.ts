import { describe, expect, it } from "vitest";
import type { QrStart, User } from "@/lib/api/types";
import {
  initialQrState,
  isPolling,
  type QrState,
  qrReducer,
  readQrAnswer,
  writeQrAnswer,
} from "./qr-state";

const code: QrStart = { url: "https://x.example/qr/abc", qr_svg: "<svg/>", expires_at: 1000 };
const waiting: QrState = { phase: "waiting", code, scanned: false };
const user = { id: 1, username: "ana" } as User;

describe("qrReducer", () => {
  it("starts and shows the code", () => {
    expect(qrReducer(initialQrState, { type: "started", code })).toEqual(waiting);
    expect(isPolling(waiting)).toBe(true);
    expect(isPolling(initialQrState)).toBe(false);
  });

  it("marks the code scanned and stays scanned", () => {
    const scanned = qrReducer(waiting, {
      type: "polled",
      res: { status: "scanned" },
      now: 10,
    });
    expect(scanned).toEqual({ ...waiting, scanned: true });
    expect(qrReducer(scanned, { type: "polled", res: { status: "pending" }, now: 20 })).toBe(
      scanned,
    );
  });

  it("keeps the same state object while nothing changes", () => {
    expect(qrReducer(waiting, { type: "polled", res: { status: "pending" }, now: 10 })).toBe(
      waiting,
    );
    expect(qrReducer(waiting, { type: "tick", now: 999 })).toBe(waiting);
  });

  it("ends on approved, denied and expired", () => {
    expect(
      qrReducer(waiting, { type: "polled", res: { status: "approved", user }, now: 1 }),
    ).toEqual({ phase: "approved", user });
    expect(qrReducer(waiting, { type: "polled", res: { status: "denied" }, now: 1 })).toEqual({
      phase: "denied",
    });
    expect(qrReducer(waiting, { type: "polled", res: { status: "expired" }, now: 1 })).toEqual({
      phase: "expired",
    });
  });

  it("treats approved without a user as an error", () => {
    expect(qrReducer(waiting, { type: "polled", res: { status: "approved" }, now: 1 }).phase).toBe(
      "error",
    );
  });

  it("expires by the clock", () => {
    expect(qrReducer(waiting, { type: "tick", now: 1000 })).toEqual({ phase: "expired" });
    expect(qrReducer(waiting, { type: "polled", res: { status: "pending" }, now: 1500 })).toEqual({
      phase: "expired",
    });
  });

  it("ignores late poll answers after the code is gone", () => {
    const denied: QrState = { phase: "denied" };
    expect(qrReducer(denied, { type: "polled", res: { status: "approved", user }, now: 1 })).toBe(
      denied,
    );
  });

  it("restarts and fails", () => {
    expect(qrReducer({ phase: "expired" }, { type: "restart" })).toEqual({ phase: "starting" });
    expect(qrReducer(waiting, { type: "failed", error: "x" })).toEqual({
      phase: "error",
      error: "x",
    });
  });
});

describe("QR answer memory", () => {
  it("remembers the answer per request", () => {
    const m = new Map<string, string>();
    const storage = {
      getItem: (k: string) => m.get(k) ?? null,
      setItem: (k: string, v: string) => void m.set(k, v),
    };
    expect(readQrAnswer("a", storage)).toBeNull();
    writeQrAnswer("a", "approve", storage);
    expect(readQrAnswer("a", storage)).toBe("approve");
    expect(readQrAnswer("b", storage)).toBeNull();
    m.set("bedocu:qr-answer:b", "junk");
    expect(readQrAnswer("b", storage)).toBeNull();
  });

  it("survives blocked storage", () => {
    const blocked = {
      getItem: () => {
        throw new Error("blocked");
      },
      setItem: () => {
        throw new Error("blocked");
      },
    };
    expect(readQrAnswer("a", blocked)).toBeNull();
    expect(() => writeQrAnswer("a", "deny", blocked)).not.toThrow();
  });
});
