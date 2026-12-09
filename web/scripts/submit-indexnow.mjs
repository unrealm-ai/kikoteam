#!/usr/bin/env node
/**
 * Submit canonical kikoteam.com URLs to IndexNow (Bing, Copilot/ChatGPT Search,
 * Yandex, Seznam, Naver, Yep).
 *
 * Usage:
 *   node scripts/submit-indexnow.mjs --dry-run
 *   node scripts/submit-indexnow.mjs
 *   node scripts/submit-indexnow.mjs --url https://www.kikoteam.com/blog/my-new-post/
 *
 * Prerequisite:
 *   web/public/<INDEXNOW_KEY>.txt must be deployed and reachable at
 *   https://www.kikoteam.com/<INDEXNOW_KEY>.txt (HTTP 200, plain-text key body).
 */

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const WEB_ROOT = path.resolve(__dirname, "..");

export const DEFAULT_HOST = "www.kikoteam.com";
export const DEFAULT_ENDPOINT = "https://api.indexnow.org/indexnow";
export const DEFAULT_SITEMAP_PATH = path.join(WEB_ROOT, "public", "sitemap.xml");
export const INDEXNOW_KEY = "c05f950ee02abe54bb30690dac5dfe0d";
export const MAX_URLS_PER_BATCH = 10_000;

const KEY_PATTERN = /^[a-zA-Z0-9-]{8,128}$/;

export function validateIndexNowKey(key) {
  if (typeof key !== "string" || !KEY_PATTERN.test(key)) {
    throw new Error(
      `Invalid IndexNow key: expected 8-128 chars matching [a-zA-Z0-9-], got ${JSON.stringify(key)}`
    );
  }
  return key;
}

export function getKeyFilePath(key = INDEXNOW_KEY, publicDir = path.join(WEB_ROOT, "public")) {
  validateIndexNowKey(key);
  return path.join(publicDir, `${key}.txt`);
}

export function verifyLocalKeyFile(key = INDEXNOW_KEY, publicDir = path.join(WEB_ROOT, "public")) {
  const filePath = getKeyFilePath(key, publicDir);
  if (!fs.existsSync(filePath)) {
    throw new Error(`Missing local IndexNow key file: ${filePath}`);
  }
  const content = fs.readFileSync(filePath, "utf8").trim();
  if (content !== key) {
    throw new Error(`IndexNow key file content mismatch in ${filePath}`);
  }
  return filePath;
}

export function parseSitemapUrls(xml) {
  const urls = [];
  const seen = new Set();
  const locRegex = /<loc>\s*([^<\s][^<]*?)\s*<\/loc>/gi;
  let match;
  while ((match = locRegex.exec(xml)) !== null) {
    const raw = match[1]
      .replaceAll("&amp;", "&")
      .replaceAll("&lt;", "<")
      .replaceAll("&gt;", ">")
      .replaceAll("&quot;", '"')
      .replaceAll("&apos;", "'");
    if (!seen.has(raw)) {
      seen.add(raw);
      urls.push(raw);
    }
  }
  return urls;
}

export function buildIndexNowPayload({
  host = DEFAULT_HOST,
  key = INDEXNOW_KEY,
  keyLocation,
  urls,
}) {
  validateIndexNowKey(key);
  if (!host || typeof host !== "string") {
    throw new Error("IndexNow host is required");
  }
  if (!Array.isArray(urls) || urls.length === 0) {
    throw new Error("At least one URL is required for IndexNow submission");
  }
  const resolvedKeyLocation = keyLocation ?? `https://${host}/${key}.txt`;
  const keyLocUrl = new URL(resolvedKeyLocation);
  if (keyLocUrl.hostname !== host) {
    throw new Error(
      `keyLocation hostname (${keyLocUrl.hostname}) must match host (${host})`
    );
  }

  const normalized = [];
  const seen = new Set();
  for (const raw of urls) {
    const parsed = new URL(raw);
    if (parsed.protocol !== "https:" && parsed.protocol !== "http:") {
      throw new Error(`Unsupported URL protocol for IndexNow: ${raw}`);
    }
    if (parsed.hostname !== host) {
      throw new Error(`URL hostname (${parsed.hostname}) does not match host (${host}): ${raw}`);
    }
    const href = parsed.toString();
    if (!seen.has(href)) {
      seen.add(href);
      normalized.push(href);
    }
  }

  return {
    host,
    key,
    keyLocation: resolvedKeyLocation,
    urlList: normalized,
  };
}

export function chunkUrls(urls, batchSize = MAX_URLS_PER_BATCH) {
  if (!Number.isInteger(batchSize) || batchSize < 1 || batchSize > MAX_URLS_PER_BATCH) {
    throw new Error(`batchSize must be an integer between 1 and ${MAX_URLS_PER_BATCH}`);
  }
  const batches = [];
  for (let i = 0; i < urls.length; i += batchSize) {
    batches.push(urls.slice(i, i + batchSize));
  }
  return batches;
}

export async function verifyLiveKeyLocation(
  keyLocation,
  expectedKey,
  { fetchImpl = globalThis.fetch, timeoutMs = 15_000 } = {}
) {
  const resp = await fetchImpl(keyLocation, {
    method: "GET",
    headers: { "user-agent": "kikoteam-indexnow/1.0" },
    signal: AbortSignal.timeout(timeoutMs),
  });
  const text = (await resp.text()).trim();
  if (resp.status !== 200 || text !== expectedKey) {
    throw new Error(
      `Live key verification failed at ${keyLocation}: HTTP ${resp.status} (deploy web/public/${expectedKey}.txt before running IndexNow)`
    );
  }
  return { status: resp.status, keyLocation };
}

export async function submitIndexNow({
  host = DEFAULT_HOST,
  key = INDEXNOW_KEY,
  keyLocation,
  urls,
  endpoint = DEFAULT_ENDPOINT,
  batchSize = MAX_URLS_PER_BATCH,
  skipKeyCheck = false,
  fetchImpl = globalThis.fetch,
  timeoutMs = 15_000,
}) {
  const fullPayload = buildIndexNowPayload({ host, key, keyLocation, urls });

  if (!skipKeyCheck) {
    await verifyLiveKeyLocation(fullPayload.keyLocation, fullPayload.key, {
      fetchImpl,
      timeoutMs,
    });
  }

  const batches = chunkUrls(fullPayload.urlList, batchSize);
  const results = [];
  for (const batch of batches) {
    const payload = {
      host: fullPayload.host,
      key: fullPayload.key,
      keyLocation: fullPayload.keyLocation,
      urlList: batch,
    };
    const resp = await fetchImpl(endpoint, {
      method: "POST",
      headers: {
        "content-type": "application/json; charset=utf-8",
        "user-agent": "kikoteam-indexnow/1.0",
      },
      body: JSON.stringify(payload),
      signal: AbortSignal.timeout(timeoutMs),
    });
    const body = await resp.text();
    if (resp.status !== 200 && resp.status !== 202) {
      throw new Error(
        `IndexNow submission failed: HTTP ${resp.status} ${resp.statusText} — ${body.slice(0, 300)}`
      );
    }
    results.push({ status: resp.status, submitted: batch.length, endpoint });
  }
  return {
    host: fullPayload.host,
    keyLocation: fullPayload.keyLocation,
    totalUrls: fullPayload.urlList.length,
    batches: results,
  };
}

export function parseCliArgs(argv) {
  const opts = {
    dryRun: false,
    skipKeyCheck: false,
    host: DEFAULT_HOST,
    key: process.env.INDEXNOW_KEY || INDEXNOW_KEY,
    endpoint: DEFAULT_ENDPOINT,
    sitemap: DEFAULT_SITEMAP_PATH,
    urls: [],
  };

  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === "--dry-run") {
      opts.dryRun = true;
    } else if (arg === "--skip-key-check") {
      opts.skipKeyCheck = true;
    } else if (arg === "--url" && argv[i + 1]) {
      opts.urls.push(argv[++i]);
    } else if (arg === "--host" && argv[i + 1]) {
      opts.host = argv[++i];
    } else if (arg === "--key" && argv[i + 1]) {
      opts.key = argv[++i];
    } else if (arg === "--endpoint" && argv[i + 1]) {
      opts.endpoint = argv[++i];
    } else if (arg === "--sitemap" && argv[i + 1]) {
      opts.sitemap = path.resolve(argv[++i]);
    } else if (arg === "--help" || arg === "-h") {
      opts.help = true;
    } else {
      throw new Error(`Unknown or incomplete argument: ${arg}`);
    }
  }
  return opts;
}

async function main() {
  const opts = parseCliArgs(process.argv.slice(2));
  if (opts.help) {
    console.log(
      "Usage: node scripts/submit-indexnow.mjs [--dry-run] [--skip-key-check] [--url <url>]... [--sitemap <path>] [--host <host>] [--endpoint <url>]"
    );
    return;
  }

  verifyLocalKeyFile(opts.key);

  const urls =
    opts.urls.length > 0
      ? opts.urls
      : parseSitemapUrls(fs.readFileSync(opts.sitemap, "utf8"));

  const payload = buildIndexNowPayload({
    host: opts.host,
    key: opts.key,
    urls,
  });

  if (opts.dryRun) {
    console.log(JSON.stringify({ dryRun: true, endpoint: opts.endpoint, payload }, null, 2));
    return;
  }

  const summary = await submitIndexNow({
    host: opts.host,
    key: opts.key,
    urls: payload.urlList,
    endpoint: opts.endpoint,
    skipKeyCheck: opts.skipKeyCheck,
  });
  console.log(JSON.stringify(summary, null, 2));
}

if (process.argv[1] && path.resolve(process.argv[1]) === __filename) {
  main().catch((err) => {
    console.error(`[indexnow] ${err.message}`);
    process.exitCode = 1;
  });
}
