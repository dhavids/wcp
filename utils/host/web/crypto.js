// wcp's encryption in plain JavaScript: AES-256-CBC with a PBKDF2-SHA256
// key, in OpenSSL's "Salted__" format, base64 encoded. Browsers only
// offer crypto.subtle on HTTPS pages, and tailnet servers use plain http.
"use strict";

const WcpCrypto = (() => {
  const ITERATIONS = 10000;

  // SHA-256

  const K = new Uint32Array([
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1,
    0x923f82a4, 0xab1c5ed5, 0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3,
    0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174, 0xe49b69c1, 0xefbe4786,
    0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
    0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147,
    0x06ca6351, 0x14292967, 0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13,
    0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85, 0xa2bfe8a1, 0xa81a664b,
    0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
    0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a,
    0x5b9cca4f, 0x682e6ff3, 0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208,
    0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
  ]);
  const SHA_IV = new Uint32Array([
    0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c,
    0x1f83d9ab, 0x5be0cd19,
  ]);
  const W = new Uint32Array(64);

  const rotr = (x, n) => (x >>> n) | (x << (32 - n));

  // compress folds one 64-byte block of data, starting at off, into h
  function compress(h, data, off) {
    for (let i = 0; i < 16; i++) {
      const j = off + i * 4;
      W[i] = (data[j] << 24) | (data[j + 1] << 16) | (data[j + 2] << 8) | data[j + 3];
    }
    for (let i = 16; i < 64; i++) {
      const a = W[i - 15], b = W[i - 2];
      const s0 = rotr(a, 7) ^ rotr(a, 18) ^ (a >>> 3);
      const s1 = rotr(b, 17) ^ rotr(b, 19) ^ (b >>> 10);
      W[i] = (W[i - 16] + s0 + W[i - 7] + s1) | 0;
    }
    let [a, b, c, d, e, f, g, hh] = h;
    for (let i = 0; i < 64; i++) {
      const t1 = (hh + (rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25)) +
        ((e & f) ^ (~e & g)) + K[i] + W[i]) | 0;
      const t2 = ((rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22)) +
        ((a & b) ^ (a & c) ^ (b & c))) | 0;
      hh = g; g = f; f = e; e = (d + t1) | 0;
      d = c; c = b; b = a; a = (t1 + t2) | 0;
    }
    h[0] += a; h[1] += b; h[2] += c; h[3] += d;
    h[4] += e; h[5] += f; h[6] += g; h[7] += hh;
  }

  // finish hashes msg on from state, which has already taken in
  // prefixLen bytes, and returns the 32-byte digest
  function finish(state, msg, prefixLen) {
    const h = new Uint32Array(state);
    const total = prefixLen + msg.length;
    const padded = new Uint8Array(Math.ceil((msg.length + 9) / 64) * 64);
    padded.set(msg);
    padded[msg.length] = 0x80;
    const bits = total * 8;
    const end = padded.length;
    padded[end - 5] = Math.floor(bits / 2 ** 32) & 0xff;
    padded[end - 4] = (bits >>> 24) & 0xff;
    padded[end - 3] = (bits >>> 16) & 0xff;
    padded[end - 2] = (bits >>> 8) & 0xff;
    padded[end - 1] = bits & 0xff;
    for (let off = 0; off < padded.length; off += 64) compress(h, padded, off);
    const out = new Uint8Array(32);
    for (let i = 0; i < 8; i++) {
      out[i * 4] = h[i] >>> 24; out[i * 4 + 1] = h[i] >>> 16;
      out[i * 4 + 2] = h[i] >>> 8; out[i * 4 + 3] = h[i];
    }
    return out;
  }

  function sha256(msg) {
    return finish(SHA_IV, msg, 0);
  }

  // PBKDF2-HMAC-SHA256

  function pbkdf2(password, salt, iterations, length) {
    let key = password.length > 64 ? sha256(password) : password;
    const ipad = new Uint8Array(64).fill(0x36), opad = new Uint8Array(64).fill(0x5c);
    for (let i = 0; i < key.length; i++) { ipad[i] ^= key[i]; opad[i] ^= key[i]; }
    const inner = new Uint32Array(SHA_IV), outer = new Uint32Array(SHA_IV);
    compress(inner, ipad, 0);
    compress(outer, opad, 0);
    const hmac = (msg) => finish(outer, finish(inner, msg, 64), 64);

    const out = new Uint8Array(length);
    for (let block = 1, pos = 0; pos < length; block++, pos += 32) {
      const first = new Uint8Array(salt.length + 4);
      first.set(salt);
      first.set([block >>> 24, block >>> 16, block >>> 8, block], salt.length);
      let u = hmac(first);
      const t = new Uint8Array(u);
      for (let i = 1; i < iterations; i++) {
        u = hmac(u);
        for (let j = 0; j < 32; j++) t[j] ^= u[j];
      }
      out.set(t.subarray(0, Math.min(32, length - pos)), pos);
    }
    return out;
  }

  // AES-256

  const SBOX = new Uint8Array(256), INV_SBOX = new Uint8Array(256);
  const MUL = {};

  function gmul(a, b) {
    let p = 0;
    for (; b; b >>= 1) {
      if (b & 1) p ^= a;
      a = ((a << 1) ^ (a & 0x80 ? 0x1b : 0)) & 0xff;
    }
    return p;
  }

  (function buildTables() {
    const inverse = new Uint8Array(256);
    for (let x = 1; x < 256; x++) {
      for (let y = 1; y < 256; y++) {
        if (gmul(x, y) === 1) { inverse[x] = y; break; }
      }
    }
    const rotl8 = (x, n) => ((x << n) | (x >>> (8 - n))) & 0xff;
    for (let x = 0; x < 256; x++) {
      const b = inverse[x];
      const s = b ^ rotl8(b, 1) ^ rotl8(b, 2) ^ rotl8(b, 3) ^ rotl8(b, 4) ^ 0x63;
      SBOX[x] = s;
      INV_SBOX[s] = x;
    }
    for (const n of [2, 3, 9, 11, 13, 14]) {
      MUL[n] = new Uint8Array(256);
      for (let x = 0; x < 256; x++) MUL[n][x] = gmul(x, n);
    }
  })();

  // expandKey returns the 15 round keys of AES-256, 16 bytes each
  function expandKey(key) {
    const w = new Uint8Array(240);
    w.set(key);
    let rcon = 1;
    for (let i = 8; i < 60; i++) {
      let t = w.slice((i - 1) * 4, i * 4);
      if (i % 8 === 0) {
        t = new Uint8Array([SBOX[t[1]] ^ rcon, SBOX[t[2]], SBOX[t[3]], SBOX[t[0]]]);
        rcon = gmul(rcon, 2);
      } else if (i % 8 === 4) {
        t = t.map((v) => SBOX[v]);
      }
      for (let j = 0; j < 4; j++) w[i * 4 + j] = w[(i - 8) * 4 + j] ^ t[j];
    }
    return w;
  }

  function addRoundKey(s, w, round) {
    for (let i = 0; i < 16; i++) s[i] ^= w[round * 16 + i];
  }

  // shiftRows moves row r of the column-major state r places left
  // (right when inverse)
  function shiftRows(s, inverse) {
    const t = s.slice();
    for (let r = 1; r < 4; r++) {
      for (let c = 0; c < 4; c++) {
        const from = inverse ? (c - r + 4) % 4 : (c + r) % 4;
        s[r + 4 * c] = t[r + 4 * from];
      }
    }
  }

  function encryptBlock(s, w) {
    addRoundKey(s, w, 0);
    for (let round = 1; round < 15; round++) {
      for (let i = 0; i < 16; i++) s[i] = SBOX[s[i]];
      shiftRows(s, false);
      if (round < 14) {
        for (let c = 0; c < 16; c += 4) {
          const [a0, a1, a2, a3] = [s[c], s[c + 1], s[c + 2], s[c + 3]];
          s[c] = MUL[2][a0] ^ MUL[3][a1] ^ a2 ^ a3;
          s[c + 1] = a0 ^ MUL[2][a1] ^ MUL[3][a2] ^ a3;
          s[c + 2] = a0 ^ a1 ^ MUL[2][a2] ^ MUL[3][a3];
          s[c + 3] = MUL[3][a0] ^ a1 ^ a2 ^ MUL[2][a3];
        }
      }
      addRoundKey(s, w, round);
    }
  }

  function decryptBlock(s, w) {
    addRoundKey(s, w, 14);
    for (let round = 13; round >= 0; round--) {
      shiftRows(s, true);
      for (let i = 0; i < 16; i++) s[i] = INV_SBOX[s[i]];
      addRoundKey(s, w, round);
      if (round > 0) {
        for (let c = 0; c < 16; c += 4) {
          const [a0, a1, a2, a3] = [s[c], s[c + 1], s[c + 2], s[c + 3]];
          s[c] = MUL[14][a0] ^ MUL[11][a1] ^ MUL[13][a2] ^ MUL[9][a3];
          s[c + 1] = MUL[9][a0] ^ MUL[14][a1] ^ MUL[11][a2] ^ MUL[13][a3];
          s[c + 2] = MUL[13][a0] ^ MUL[9][a1] ^ MUL[14][a2] ^ MUL[11][a3];
          s[c + 3] = MUL[11][a0] ^ MUL[13][a1] ^ MUL[9][a2] ^ MUL[14][a3];
        }
      }
    }
  }

  // Base64, chunked so large files don't overflow the call stack

  function toBase64(bytes) {
    let bin = "";
    for (let i = 0; i < bytes.length; i += 0x8000) {
      bin += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
    }
    return btoa(bin);
  }

  function fromBase64(text) {
    const bin = atob(text.replace(/\s+/g, ""));
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  }

  // Public functions

  const MAGIC = new TextEncoder().encode("Salted__");

  function deriveKeyIV(password, salt) {
    const derived = pbkdf2(new TextEncoder().encode(password), salt, ITERATIONS, 48);
    return [expandKey(derived.subarray(0, 32)), derived.slice(32, 48)];
  }

  // encrypt returns plain (a Uint8Array) encrypted with password, in the
  // base64 text wcp uploads
  function encrypt(plain, password) {
    const salt = crypto.getRandomValues(new Uint8Array(8));
    const [w, iv] = deriveKeyIV(password, salt);
    const padLen = 16 - (plain.length % 16);
    const out = new Uint8Array(16 + plain.length + padLen);
    out.set(MAGIC);
    out.set(salt, 8);
    out.set(plain, 16);
    out.fill(padLen, 16 + plain.length);
    let prev = iv;
    for (let off = 16; off < out.length; off += 16) {
      const block = out.subarray(off, off + 16);
      for (let i = 0; i < 16; i++) block[i] ^= prev[i];
      encryptBlock(block, w);
      prev = block;
    }
    return toBase64(out);
  }

  // decrypt reverses encrypt, throwing when the text isn't wcp's format
  // or the password is wrong
  function decrypt(text, password) {
    const raw = fromBase64(text);
    if (raw.length < 32 || (raw.length - 16) % 16 !== 0 ||
      !MAGIC.every((b, i) => raw[i] === b)) {
      throw new Error("not encrypted by wcp");
    }
    const [w, iv] = deriveKeyIV(password, raw.subarray(8, 16));
    const out = raw.slice(16);
    let prev = iv;
    for (let off = 0; off < out.length; off += 16) {
      const block = out.subarray(off, off + 16);
      const saved = block.slice();
      decryptBlock(block, w);
      for (let i = 0; i < 16; i++) block[i] ^= prev[i];
      prev = saved;
    }
    const padLen = out[out.length - 1];
    const padding = out.subarray(out.length - padLen);
    if (padLen < 1 || padLen > 16 || !padding.every((b) => b === padLen)) {
      throw new Error("wrong key");
    }
    return out.subarray(0, out.length - padLen);
  }

  return { encrypt, decrypt, sha256, pbkdf2 };
})();

if (typeof module !== "undefined") module.exports = WcpCrypto;
