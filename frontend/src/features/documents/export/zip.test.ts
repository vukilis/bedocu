import { describe, expect, it } from "vitest";
import { crc32, zipStore } from "./zip";

const enc = new TextEncoder();

/** Reads the entries back through the central directory. */
function readZip(zip: Uint8Array) {
  const v = new DataView(zip.buffer, zip.byteOffset, zip.byteLength);
  const end = zip.length - 22;
  expect(v.getUint32(end, true)).toBe(0x06054b50);
  const count = v.getUint16(end + 10, true);
  let p = v.getUint32(end + 16, true);
  const out: { name: string; data: string; crc: number }[] = [];
  for (let i = 0; i < count; i++) {
    expect(v.getUint32(p, true)).toBe(0x02014b50);
    const crc = v.getUint32(p + 16, true);
    const size = v.getUint32(p + 20, true);
    const nameLen = v.getUint16(p + 28, true);
    const local = v.getUint32(p + 42, true);
    const name = new TextDecoder().decode(zip.subarray(p + 46, p + 46 + nameLen));
    expect(v.getUint32(local, true)).toBe(0x04034b50);
    expect(v.getUint16(local + 8, true)).toBe(0); // stored
    expect(v.getUint32(local + 14, true)).toBe(crc);
    const start = local + 30 + v.getUint16(local + 26, true) + v.getUint16(local + 28, true);
    const data = new TextDecoder().decode(zip.subarray(start, start + size));
    out.push({ name, data, crc });
    p += 46 + nameLen + v.getUint16(p + 30, true) + v.getUint16(p + 32, true);
  }
  return out;
}

describe("crc32", () => {
  it("matches known values", () => {
    expect(crc32(new Uint8Array())).toBe(0);
    expect(crc32(enc.encode("hello"))).toBe(0x3610a686);
    expect(crc32(enc.encode("The quick brown fox jumps over the lazy dog"))).toBe(0x414fa339);
  });
});

describe("zipStore", () => {
  it("writes entries that read back unchanged", () => {
    const zip = zipStore([
      { name: "n.textbundle/", data: new Uint8Array() },
      { name: "n.textbundle/text.md", data: enc.encode("# Beleške\n") },
      { name: "n.textbundle/assets/a.png", data: new Uint8Array([1, 2, 3]) },
    ]);
    const entries = readZip(zip);
    expect(entries.map((e) => e.name)).toEqual([
      "n.textbundle/",
      "n.textbundle/text.md",
      "n.textbundle/assets/a.png",
    ]);
    expect(entries[1]?.data).toBe("# Beleške\n");
    expect(entries[1]?.crc).toBe(crc32(enc.encode("# Beleške\n")));
  });

  it("writes an empty archive", () => {
    const zip = zipStore([]);
    expect(zip.length).toBe(22);
    expect(readZip(zip)).toEqual([]);
  });
});
