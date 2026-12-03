// Random secrets for activation codes and device tokens.

// Crockford-style alphabet: no 0/O, 1/I/L, so codes survive being read aloud.
const ALPHABET = "23456789ABCDEFGHJKMNPQRSTUVWXYZ";

// License key: "WASYNC-" + 25 random characters in five groups of five
// (~124 bits), e.g. "WASYNC-K7QMX-2RT9H-NCW4P-8ZT3M-QH6VD".
export function activationCode(): string {
  const limit = 256 - (256 % ALPHABET.length); // rejection sampling: no modulo bias
  let chars = "";
  while (chars.length < 25) {
    for (const b of crypto.getRandomValues(new Uint8Array(64))) {
      if (b < limit && chars.length < 25) chars += ALPHABET[b % ALPHABET.length];
    }
  }
  return "WASYNC-" + chars.match(/.{5}/g)!.join("-");
}

// Keys are compared case-, space- and dash-insensitively, with or without the prefix.
export function normalizeCode(c: string) {
  const s = c.toUpperCase().replace(/[^0-9A-Z]/g, "");
  return s.length === 31 && s.startsWith("WASYNC") ? s.slice(6) : s;
}

export function deviceToken(): string {
  const b = crypto.getRandomValues(new Uint8Array(32));
  return [...b].map((x) => x.toString(16).padStart(2, "0")).join("");
}
