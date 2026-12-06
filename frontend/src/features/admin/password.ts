// No look-alike characters (0/O, 1/l/I), so a temp password can be read out.
const alphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789";

/** A random temporary password (crypto RNG, no modulo bias). */
export function generatePassword(length = 16): string {
  const out: string[] = [];
  const buf = new Uint8Array(length * 2);
  while (out.length < length) {
    crypto.getRandomValues(buf);
    for (const b of buf) {
      // 256 - 256 % 55 = 220: reject values that would bias the result.
      if (b < 256 - (256 % alphabet.length) && out.length < length) {
        out.push(alphabet.charAt(b % alphabet.length));
      }
    }
  }
  return out.join("");
}
