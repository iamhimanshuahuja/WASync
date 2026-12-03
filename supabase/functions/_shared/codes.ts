// Random secrets for activation codes and device tokens.

// Crockford-style alphabet: no 0/O, 1/I/L, so codes survive being read aloud.
const ALPHABET = "23456789ABCDEFGHJKMNPQRSTUVWXYZ";

// 15 random characters in three groups of five, e.g. "K7QMX-2RT9H-NCW4P" (~74 bits).
export function activationCode(): string {
  const limit = 256 - (256 % ALPHABET.length); // rejection sampling: no modulo bias
  let chars = "";
  while (chars.length < 15) {
    for (const b of crypto.getRandomValues(new Uint8Array(32))) {
      if (b < limit && chars.length < 15) chars += ALPHABET[b % ALPHABET.length];
    }
  }
  return chars.match(/.{5}/g)!.join("-");
}

// Codes are compared case- and dash-insensitively.
export const normalizeCode = (c: string) => c.toUpperCase().replace(/[^0-9A-Z]/g, "");

export function deviceToken(): string {
  const b = crypto.getRandomValues(new Uint8Array(32));
  return [...b].map((x) => x.toString(16).padStart(2, "0")).join("");
}
