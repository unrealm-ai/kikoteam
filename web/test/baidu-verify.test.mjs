import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const WEB_ROOT = path.resolve(__dirname, "..");

test("Baidu Search Resource Platform verification file exists with exact token", () => {
  const verifyPath = path.join(WEB_ROOT, "public", "baidu_verify_codeva-aIEHCv6rDp.html");
  assert.ok(fs.existsSync(verifyPath), `missing ${verifyPath}`);
  const content = fs.readFileSync(verifyPath, "utf8");
  assert.equal(content, "1f247655a5d775b233081de9336867de");
  assert.equal(Buffer.byteLength(content, "utf8"), 32);
});
