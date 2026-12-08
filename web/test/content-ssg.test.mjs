import test from 'node:test';
import assert from 'node:assert/strict';
import * as fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { buildContent, parseFrontmatter, safeJsonLd } from '../scripts/build-content.mjs';

const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

test('parseFrontmatter parses scalars, inline arrays, string lists, and object lists', () => {
  const sample = `---
title: "Hello: KIKO"
order: 2
featured: true
tags: ["AI员工", "MCP"]
related:
  - /docs/overview/
  - /blog/post/
faq:
  - q: "What is KIKO?"
    a: "KIKO (kikoteam.com) is an AI employee platform."
---

Body paragraph.
`;
  const { data, body } = parseFrontmatter(sample, 'sample.md');
  assert.equal(data.title, 'Hello: KIKO');
  assert.equal(data.order, 2);
  assert.equal(data.featured, true);
  assert.deepEqual(data.tags, ['AI员工', 'MCP']);
  assert.deepEqual(data.related, ['/docs/overview/', '/blog/post/']);
  assert.deepEqual(data.faq, [{ q: 'What is KIKO?', a: 'KIKO (kikoteam.com) is an AI employee platform.' }]);
  assert.equal(body.trim(), 'Body paragraph.');
});

test('safeJsonLd escapes closing script sequences and HTML metacharacters', () => {
  const serialized = safeJsonLd({ text: '</script><img src=x onerror=alert(1)>&' });
  assert.equal(serialized.includes('</script>'), false);
  assert.equal(serialized.includes('<'), false);
  assert.equal(serialized.includes('>'), false);
  assert.deepEqual(JSON.parse(serialized), { text: '</script><img src=x onerror=alert(1)>&' });
});

test('buildContent emits complete HTML, .md mirrors, valid JSON-LD, hreflang, RSS, sitemap, and llms.txt', async () => {
  const tmpOut = await fs.mkdtemp(path.join(os.tmpdir(), 'kiko-ssg-test-'));
  try {
    const res = await buildContent({ webRoot, outDir: tmpOut });
    assert.ok(res.counts.zhDocs >= 10, `expected >=10 zh docs, got ${res.counts.zhDocs}`);
    assert.ok(res.counts.zhPosts >= 6, `expected >=6 zh blog posts, got ${res.counts.zhPosts}`);
    assert.ok(res.counts.enDocs >= 2, `expected >=2 en docs, got ${res.counts.enDocs}`);
    assert.ok(res.counts.enPosts >= 1, `expected >=1 en blog post, got ${res.counts.enPosts}`);

    // Verify essential files exist.
    const requiredFiles = [
      'content-assets/site.css',
      'content-assets/site.js',
      'content-assets/media/cover-guide-2026.webp',
      'content-assets/media/cover-rpa-vs-ai.webp',
      'content-assets/media/cover-team-shift.webp',
      'content-assets/media/cover-openclaw-cloud.webp',
      'docs/index.html',
      'docs/index.md',
      'docs/overview/index.html',
      'docs/overview.md',
      'docs/quickstart/index.html',
      'docs/quickstart.md',
      'blog/index.html',
      'blog/index.md',
      'blog/rss.xml',
      'blog/ai-digital-employee-guide-2026/index.html',
      'blog/ai-digital-employee-guide-2026.md',
      'en/docs/index.html',
      'en/docs/index.md',
      'en/docs/overview/index.html',
      'en/docs/overview.md',
      'en/docs/quickstart/index.html',
      'en/blog/index.html',
      'en/blog/index.md',
      'en/blog/rss.xml',
      'en/blog/enterprise-ai-employee-platform-guide/index.html',
      'sitemap.xml',
      'llms.txt',
      'llms-full.txt',
    ];
    for (const rel of requiredFiles) {
      const stat = await fs.stat(path.join(tmpOut, rel));
      assert.ok(stat.isFile() && stat.size > 0, `expected non-empty file ${rel}`);
    }

    // Verify every generated HTML page has canonical, meta description, direct content, no noindex, and valid JSON-LD.
    const htmlFiles = [];
    async function walk(dir) {
      for (const entry of await fs.readdir(dir, { withFileTypes: true })) {
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) await walk(full);
        else if (entry.name.endsWith('.html')) htmlFiles.push(full);
      }
    }
    await walk(tmpOut);
    assert.equal(htmlFiles.length, res.pagesCount + 4);

    for (const file of htmlFiles) {
      const html = await fs.readFile(file, 'utf8');
      assert.match(html, /<link rel="canonical" href="https:\/\/www\.kikoteam\.com\/[^"]*\/" \/>/, file);
      assert.match(html, /<meta name="description" content="[^"]+" \/>/, file);
      assert.match(html, /<link rel="alternate" type="text\/markdown"/, file);
      assert.match(html, /<meta name="robots" content="index, follow[^"]*" \/>/, file);
      assert.equal(/<meta name="robots"[^>]*noindex/i.test(html), false, `unexpected noindex meta in ${file}`);
      assert.match(html, /<h1>[\s\S]+?<\/h1>/, file);
      assert.match(html, /class="k-lang-switch"[^>]*>(?:EN|中文)<\/a>/, `missing language switcher label in ${file}`);
      const jsonLdMatch = /<script type="application\/ld\+json">\s*([\s\S]*?)\s*<\/script>/.exec(html);
      assert.ok(jsonLdMatch, `missing JSON-LD in ${file}`);
      const parsed = JSON.parse(jsonLdMatch[1]);
      assert.equal(parsed['@context'], 'https://schema.org', file);
      assert.ok(Array.isArray(parsed['@graph']) && parsed['@graph'].length >= 3, file);
    }

    // Verify bidirectional hreflang on paired zh/en quickstart pages & HowTo + FAQPage schemas.
    const zhQuickstart = await fs.readFile(path.join(tmpOut, 'docs/quickstart/index.html'), 'utf8');
    assert.match(zhQuickstart, /hreflang="zh-CN" href="https:\/\/www\.kikoteam\.com\/docs\/quickstart\/"/);
    assert.match(zhQuickstart, /hreflang="en" href="https:\/\/www\.kikoteam\.com\/en\/docs\/quickstart\/"/);
    assert.match(zhQuickstart, /hreflang="x-default" href="https:\/\/www\.kikoteam\.com\/docs\/quickstart\/"/);
    assert.match(zhQuickstart, /"@type": "HowTo"/);
    assert.match(zhQuickstart, /"@type": "FAQPage"/);
    assert.match(zhQuickstart, /class="k-alert k-alert-important"/);

    // Verify GitHub alerts do not leak literal [!TIP] / [!NOTE] / [!IMPORTANT] tokens.
    const zhDeploy = await fs.readFile(path.join(tmpOut, 'docs/self-hosted-deployment/index.html'), 'utf8');
    assert.equal(zhDeploy.includes('[!CAUTION]'), false);
    assert.match(zhDeploy, /class="k-alert k-alert-caution"/);

    // Verify sitemap.xml contains expected count & xhtml:link alternates.
    const sitemap = await fs.readFile(path.join(tmpOut, 'sitemap.xml'), 'utf8');
    const locCount = (sitemap.match(/<loc>/g) || []).length;
    assert.equal(locCount, res.pagesCount + 5); // root / + 4 indexes + all articles
    assert.match(sitemap, /xmlns:xhtml="http:\/\/www\.w3\.org\/1999\/xhtml"/);
    assert.match(sitemap, /https:\/\/www\.kikoteam\.com\/en\/blog\/enterprise-ai-employee-platform-guide\//);

    // Verify RSS feeds list posts.
    const zhRss = await fs.readFile(path.join(tmpOut, 'blog/rss.xml'), 'utf8');
    assert.equal((zhRss.match(/<item>/g) || []).length, res.counts.zhPosts);
    const enRss = await fs.readFile(path.join(tmpOut, 'en/blog/rss.xml'), 'utf8');
    assert.equal((enRss.match(/<item>/g) || []).length, res.counts.enPosts);

    // Verify llms.txt references docs, blog, en pages, and .md mirrors.
    const llms = await fs.readFile(path.join(tmpOut, 'llms.txt'), 'utf8');
    assert.match(llms, /https:\/\/www\.kikoteam\.com\/docs\//);
    assert.match(llms, /https:\/\/www\.kikoteam\.com\/blog\//);
    assert.match(llms, /https:\/\/www\.kikoteam\.com\/en\/docs\//);
    assert.match(llms, /https:\/\/www\.kikoteam\.com\/docs\/quickstart\.md/);

    // Verify committed public/ SEO files stay synchronized with SSG output.
    for (const pubFile of ['sitemap.xml', 'llms.txt', 'llms-full.txt']) {
      const committed = await fs.readFile(path.join(webRoot, 'public', pubFile), 'utf8');
      const generated = await fs.readFile(path.join(tmpOut, pubFile), 'utf8');
      assert.equal(committed, generated, `web/public/${pubFile} is stale; run npm run sync:seo`);
    }
  } finally {
    await fs.rm(tmpOut, { recursive: true, force: true });
  }
});
