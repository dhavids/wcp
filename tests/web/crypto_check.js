// Checks the browser crypto (utils/host/web/crypto.js) against Node's own
// SHA-256 and PBKDF2, and against the Go cipher package in both directions.
//
//   node tests/web/crypto_check.js      (from anywhere, with go on PATH)
"use strict";

const nodeCrypto = require("crypto");
const fs = require("fs");
const os = require("os");
const path = require("path");
const { execFileSync } = require("child_process");
const W = require("../../utils/host/web/crypto.js");

const repo = path.join(__dirname, "..", "..");
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "wcp-xcheck-"));
const helper = path.join(tmp, "xcheck");
execFileSync("go", ["build", "-o", helper, "./tests/web/xcheck"], { cwd: repo });

let fails = 0;

function ok(name, cond) {
  console.log((cond ? "PASS " : "FAIL ") + name);
  if (!cond) fails++;
}

const hex = (b) => Buffer.from(b).toString("hex");

function go(mode, key, input) {
  return execFileSync(helper, [mode, key], {
    input: input + "\n", maxBuffer: 1 << 28,
  }).toString();
}

for (const n of [0, 3, 55, 56, 63, 64, 65, 200]) {
  const m = nodeCrypto.randomBytes(n);
  const want = nodeCrypto.createHash("sha256").update(m).digest("hex");
  ok(`sha256 ${n} bytes`, hex(W.sha256(m)) === want);
}

for (const pw of ["Akey1234567890abcdefg", "x".repeat(70)]) {
  const salt = nodeCrypto.randomBytes(8);
  const want = nodeCrypto.pbkdf2Sync(pw, salt, 10000, 48, "sha256").toString("hex");
  const got = hex(W.pbkdf2(Buffer.from(pw), salt, 10000, 48));
  ok(`pbkdf2 password of ${pw.length}`, got === want);
}

const key = "AbC123xyz9QwErTy7788";
const samples = [
  Buffer.alloc(0), Buffer.from("a"), Buffer.from("café naïve ✓ unicode\r\n"),
  nodeCrypto.randomBytes(15), nodeCrypto.randomBytes(16), nodeCrypto.randomBytes(17),
  nodeCrypto.randomBytes(1 << 20),
];
for (const s of samples) {
  const plain = W.decrypt(go("enc", key, s.toString("base64")), key);
  ok(`go -> js, ${s.length} bytes`, Buffer.from(plain).equals(s));
  const sealed = W.encrypt(new Uint8Array(s), key);
  ok(`js -> go, ${s.length} bytes`, go("dec", key, sealed) === s.toString("base64"));
}

let threw = false;
try {
  W.decrypt(go("enc", key, Buffer.from("secret").toString("base64")), "wrongkey12345678");
} catch (err) {
  threw = true;
}
ok("a wrong key throws", threw);

fs.rmSync(tmp, { recursive: true });
console.log(fails ? `${fails} FAILED` : "all passed");
process.exit(fails ? 1 : 0);
