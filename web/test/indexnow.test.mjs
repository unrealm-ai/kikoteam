import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
  DEFAULT_HOST,
  DEFAULT_SITEMAP_PATH,
  INDEXNOW_KEY,
  buildIndexNowPayload,
  chunkUrls,
  parseSitemapUrls,
  submitIndexNow,
  verifyLocalKeyFile,
} from "../scripts/submit-indexnow.mjs";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const WEB_ROOT = path.resolve(__dirname, "..");

test("IndexNow key and public verification file are present and consistent", () => {
  assert.match(INDEXNOW_KEY, /^[a-f0-9]{32}$/);
  const keyFile = verifyLocalKeyFile(INDEXNOW_KEY, path.join(WEB_ROOT, "public"));
  const raw = fs.readFileSync(keyFile, "utf8");
  assert.equal(raw, INDEXNOW_KEY);
});

test("parseSitemapUrls extracts all canonical public URLs from web/public/sitemap.xml", () => {
  const xml = fs.readFileSync(DEFAULT_SITEMAP_PATH, "utf8");
  const urls = parseSitemapUrls(xml);
  assert.ok(urls.length >= 28, `expected >= 28 URLs in sitemap.xml, got ${urls.length}`);
  assert.ok(urls.includes("https://www.kikoteam.com/"));
  assert.ok(urls.includes("https://www.kikoteam.com/docs/"));
  assert.ok(urls.includes("https://www.kikoteam.com/blog/"));
  assert.ok(urls.includes("https://www.kikoteam.com/en/docs/"));
  assert.ok(urls.includes("https://www.kikoteam.com/en/blog/"));
  assert.equal(new Set(urls).size, urls.length);
});

test("buildIndexNowPayload validates host, key, and deduplicates URLs", () => {
  const payload = buildIndexNowPayload({
    urls: [
      "https://www.kikoteam.com/",
      "https://www.kikoteam.com/docs/",
      "https://www.kikoteam.com/docs/",
    ],
  });
  assert.equal(payload.host, DEFAULT_HOST);
  assert.equal(payload.key, INDEXNOW_KEY);
  assert.equal(payload.keyLocation, `https://${DEFAULT_HOST}/${INDEXNOW_KEY}.txt`);
  assert.deepEqual(payload.urlList, [
    "https://www.kikoteam.com/",
    "https://www.kikoteam.com/docs/",
  ]);

  assert.throws(() =>
    buildIndexNowPayload({
      urls: ["https://example.com/docs/"],
    })
  );
  assert.throws(() =>
    buildIndexNowPayload({
      key: "bad key!",
      urls: ["https://www.kikoteam.com/"],
    })
  );
});

test("submitIndexNow verifies live key file and posts batched JSON payload", async () => {
  const calls = [];
  const fakeFetch = async (url, init) => {
    calls.push({ url, method: init.method, body: init.body ? JSON.parse(init.body) : null });
    if (init.method === "GET") {
      return new Response(INDEXNOW_KEY, { status: 200 });
    }
    return new Response("", { status: 202 });
  };

  assert.equal(chunkUrls(["a", "b", "c"], 2).length, 2);

  const summary = await submitIndexNow({
    urls: [
      "https://www.kikoteam.com/",
      "https://www.kikoteam.com/docs/",
      "https://www.kikoteam.com/blog/",
    ],
    batchSize: 2,
    fetchImpl: fakeFetch,
  });

  assert.equal(summary.totalUrls, 3);
  assert.equal(summary.batches.length, 2);
  assert.equal(calls[0].method, "GET");
  assert.equal(calls[0].url, `https://www.kikoteam.com/${INDEXNOW_KEY}.txt`);
  assert.equal(calls[1].method, "POST");
  assert.equal(calls[1].body.urlList.length, 2);
  assert.equal(calls[2].method, "POST");
  assert.equal(calls[2].body.urlList.length, 1);

  await assert.rejects(() =>
    submitIndexNow({
      urls: ["https://www.kikoteam.com/"],
      fetchImpl: async () => new Response("404 page not found", { status: 404 }),
    })
  );
});

test("submit-indexnow CLI --dry-run prints valid JSON payload without network calls", () => {
  const out = execFileSync(
    process.execPath,
    [path.join(WEB_ROOT, "scripts", "submit-indexnow.mjs"), "--dry-run"],
    { encoding: "utf8" }
  );
  const parsed = JSON.parse(out);
  assert.equal(parsed.dryRun, true);
  assert.equal(parsed.endpoint, "https://api.indexnow.org/indexnow");
  assert.equal(parsed.payload.host, DEFAULT_HOST);
  assert.equal(parsed.payload.key, INDEXNOW_KEY);
  assert.ok(parsed.payload.urlList.length >= 28);
});
