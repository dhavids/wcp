// Sealed boxes for the inbox, matching Go's nacl/box SealAnonymous and
// OpenAnonymous (libsodium's crypto_box_seal): an ephemeral key pair,
// a nonce of BLAKE2b-192(ephemeral public || recipient public), and
// the box itself from TweetNaCl (nacl.js).
"use strict";

const WcpBox = (() => {
  const nacl = typeof module !== "undefined" ? require("./nacl.js") : self.nacl;
  const PUBLIC_LEN = 32;
  const NONCE_LEN = 24;
  const MASK = (1n << 64n) - 1n;

  // BLAKE2b, unkeyed, for short inputs: it only ever hashes two keys

  const IV = [
    0x6a09e667f3bcc908n, 0xbb67ae8584caa73bn, 0x3c6ef372fe94f82bn,
    0xa54ff53a5f1d36f1n, 0x510e527fade682d1n, 0x9b05688c2b3e6c1fn,
    0x1f83d9abfb41bd6bn, 0x5be0cd19137e2179n,
  ];
  const SIGMA = [
    [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15],
    [14, 10, 4, 8, 9, 15, 13, 6, 1, 12, 0, 2, 11, 7, 5, 3],
    [11, 8, 12, 0, 5, 2, 15, 13, 10, 14, 3, 6, 7, 1, 9, 4],
    [7, 9, 3, 1, 13, 12, 11, 14, 2, 6, 5, 10, 4, 0, 15, 8],
    [9, 0, 5, 7, 2, 4, 10, 15, 14, 1, 11, 12, 6, 8, 3, 13],
    [2, 12, 6, 10, 0, 11, 8, 3, 4, 13, 7, 5, 15, 14, 1, 9],
    [12, 5, 1, 15, 14, 13, 4, 10, 0, 7, 6, 3, 9, 2, 8, 11],
    [13, 11, 7, 14, 12, 1, 3, 9, 5, 0, 15, 4, 8, 6, 2, 10],
    [6, 15, 14, 9, 11, 3, 0, 8, 12, 2, 13, 7, 1, 4, 10, 5],
    [10, 2, 8, 4, 7, 6, 1, 5, 15, 11, 9, 14, 3, 12, 13, 0],
  ];

  const rotr = (x, n) => ((x >> n) | (x << (64n - n))) & MASK;

  function mix(v, a, b, c, d, x, y) {
    v[a] = (v[a] + v[b] + x) & MASK;
    v[d] = rotr(v[d] ^ v[a], 32n);
    v[c] = (v[c] + v[d]) & MASK;
    v[b] = rotr(v[b] ^ v[c], 24n);
    v[a] = (v[a] + v[b] + y) & MASK;
    v[d] = rotr(v[d] ^ v[a], 16n);
    v[c] = (v[c] + v[d]) & MASK;
    v[b] = rotr(v[b] ^ v[c], 63n);
  }

  function compress(h, block, counter, last) {
    const m = [];
    for (let i = 0; i < 16; i++) {
      let word = 0n;
      for (let j = 7; j >= 0; j--) word = (word << 8n) | BigInt(block[i * 8 + j]);
      m.push(word);
    }
    const v = h.concat(IV);
    v[12] ^= BigInt(counter);
    if (last) v[14] ^= MASK;
    for (let round = 0; round < 12; round++) {
      const s = SIGMA[round % 10];
      mix(v, 0, 4, 8, 12, m[s[0]], m[s[1]]);
      mix(v, 1, 5, 9, 13, m[s[2]], m[s[3]]);
      mix(v, 2, 6, 10, 14, m[s[4]], m[s[5]]);
      mix(v, 3, 7, 11, 15, m[s[6]], m[s[7]]);
      mix(v, 0, 5, 10, 15, m[s[8]], m[s[9]]);
      mix(v, 1, 6, 11, 12, m[s[10]], m[s[11]]);
      mix(v, 2, 7, 8, 13, m[s[12]], m[s[13]]);
      mix(v, 3, 4, 9, 14, m[s[14]], m[s[15]]);
    }
    for (let i = 0; i < 8; i++) h[i] ^= v[i] ^ v[i + 8];
  }

  // blake2b hashes data to outLen bytes (1 to 64)
  function blake2b(data, outLen) {
    const h = IV.slice();
    h[0] ^= 0x01010000n ^ BigInt(outLen);
    const block = new Uint8Array(128);
    let done = 0;
    while (data.length - done > 128) {
      compress(h, data.subarray(done, done + 128), done + 128, false);
      done += 128;
    }
    block.set(data.subarray(done));
    compress(h, block, data.length, true);
    const out = new Uint8Array(outLen);
    for (let i = 0; i < outLen; i++) {
      out[i] = Number((h[i >> 3] >> BigInt(8 * (i & 7))) & 0xffn);
    }
    return out;
  }

  function sealNonce(ephemeral, recipient) {
    const both = new Uint8Array(2 * PUBLIC_LEN);
    both.set(ephemeral);
    both.set(recipient, PUBLIC_LEN);
    return blake2b(both, NONCE_LEN);
  }

  // seal encrypts msg so only the holder of recipient's private key
  // can open it
  function seal(msg, recipient) {
    const ephemeral = nacl.box.keyPair();
    const nonce = sealNonce(ephemeral.publicKey, recipient);
    const boxed = nacl.box(msg, nonce, recipient, ephemeral.secretKey);
    const out = new Uint8Array(PUBLIC_LEN + boxed.length);
    out.set(ephemeral.publicKey);
    out.set(boxed, PUBLIC_LEN);
    return out;
  }

  // open returns a sealed message's bytes, or null if it was not sealed
  // to this key pair or was changed
  function open(sealed, publicKey, privateKey) {
    if (sealed.length < PUBLIC_LEN + nacl.box.overheadLength) return null;
    const ephemeral = sealed.subarray(0, PUBLIC_LEN);
    const nonce = sealNonce(ephemeral, publicKey);
    return nacl.box.open(sealed.subarray(PUBLIC_LEN), nonce, ephemeral, privateKey);
  }

  return { seal, open, blake2b };
})();

if (typeof module !== "undefined") module.exports = WcpBox;
