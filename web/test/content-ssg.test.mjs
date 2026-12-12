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
    assert.ok(res.counts.zhDocs >= 12, `expected >=12 zh docs, got ${res.counts.zhDocs}`);
    assert.ok(res.counts.zhPosts >= 8, `expected >=8 zh blog posts, got ${res.counts.zhPosts}`);
    assert.equal(res.counts.enDocs, res.counts.zhDocs, `expected enDocs (${res.counts.enDocs}) === zhDocs (${res.counts.zhDocs})`);
    assert.equal(res.counts.enPosts, res.counts.zhPosts, `expected enPosts (${res.counts.enPosts}) === zhPosts (${res.counts.zhPosts})`);
    assert.equal(res.counts.templates, 7, `expected 7 official templates, got ${res.counts.templates}`);
    assert.equal(res.counts.hasZhLanding, true, 'expected web/content/zh/landing.html to be emitted');
    assert.equal(res.counts.hasEnLanding, true, 'expected web/content/en/landing.html to be emitted');
    assert.equal(res.counts.hasZhAngel, true, 'expected web/content/zh/angel.html to be emitted');
    assert.equal(res.counts.hasEnAngel, true, 'expected web/content/en/angel.html to be emitted');

    // Verify essential files exist.
    const requiredFiles = [
      'content-assets/site.css',
      'content-assets/site.js',
      'content-assets/media/cover-guide-2026.webp',
      'content-assets/media/cover-rpa-vs-ai.webp',
      'content-assets/media/cover-team-shift.webp',
      'content-assets/media/cover-openclaw-cloud.webp',
      '_landing/index.html',
      'angel/index.html',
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
      'en/index.html',
      'en/angel/index.html',
      'en/docs/index.html',
      'en/docs/index.md',
      'en/docs/overview/index.html',
      'en/docs/overview.md',
      'en/docs/quickstart/index.html',
      'en/docs/skills-and-mcp/index.html',
      'en/docs/self-hosted-deployment/index.html',
      'en/blog/index.html',
      'en/blog/index.md',
      'en/blog/rss.xml',
      'en/blog/enterprise-ai-employee-platform-guide/index.html',
      'en/blog/coze-dify-betteryeah-vs-kiko/index.html',
      'templates/index.html',
      'templates/index.md',
      'templates/business-analyst/index.html',
      'templates/business-analyst.md',
      'en/templates/index.html',
      'en/templates/index.md',
      'en/templates/business-analyst/index.html',
      'en/templates/business-analyst.md',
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
    // 4 docs/blog indexes + 2 template indexes + 2*templates detail pages + _landing/index.html + en/index.html + angel/index.html + en/angel/index.html + all articles
    const expectedHtmlCount = res.pagesCount + 4 + 2 + res.counts.templates * 2 + 4;
    assert.equal(htmlFiles.length, expectedHtmlCount);

    const zhLandingPath = path.join(tmpOut, '_landing', 'index.html');
    const enLandingPath = path.join(tmpOut, 'en', 'index.html');
    const zhAngelPath = path.join(tmpOut, 'angel', 'index.html');
    const enAngelPath = path.join(tmpOut, 'en', 'angel', 'index.html');
    for (const file of htmlFiles) {
      const html = await fs.readFile(file, 'utf8');
      assert.match(html, /<link rel="canonical" href="https:\/\/www\.kikoteam\.com\/(?:[^"]*\/)?"\s*\/?>/, file);
      assert.match(html, /<meta name="description" content="[^"]+"\s*\/?>/, file);
      assert.match(html, /<meta name="robots" content="index, follow[^"]*"\s*\/?>/, file);
      assert.equal(/<meta name="robots"[^>]*noindex/i.test(html), false, `unexpected noindex meta in ${file}`);
      assert.match(html, /<h1>[\s\S]+?<\/h1>/, file);
      const jsonLdMatch = /<script type="application\/ld\+json">\s*([\s\S]*?)\s*<\/script>/.exec(html);
      assert.ok(jsonLdMatch, `missing JSON-LD in ${file}`);
      const parsed = JSON.parse(jsonLdMatch[1]);
      assert.equal(parsed['@context'], 'https://schema.org', file);
      assert.ok(Array.isArray(parsed['@graph']) && parsed['@graph'].length >= 3, file);
      if (file === zhLandingPath) {
        assert.match(html, /<html lang="zh-CN">/, file);
        assert.match(html, /<link rel="canonical" href="https:\/\/www\.kikoteam\.com\/"\s*\/?>/, file);
        assert.match(html, /hreflang="zh-CN" href="https:\/\/www\.kikoteam\.com\/"/, file);
        assert.match(html, /hreflang="en" href="https:\/\/www\.kikoteam\.com\/en\/"/, file);
        assert.match(html, /href="\/login"/, file);
        assert.match(html, /href="\/en\/"/, file);
      } else if (file === enLandingPath) {
        assert.match(html, /<html lang="en">/, file);
        assert.match(html, /hreflang="zh-CN" href="https:\/\/www\.kikoteam\.com\/"/, file);
        assert.match(html, /hreflang="en" href="https:\/\/www\.kikoteam\.com\/en\/"/, file);
        assert.match(html, /href="\/login\?lang=en"/, file);
        assert.match(html, /href="\/en\/angel\/"/, file);
      } else if (file === zhAngelPath) {
        assert.match(html, /<html lang="zh-CN">/, file);
        assert.match(html, /<link rel="canonical" href="https:\/\/www\.kikoteam\.com\/angel\/"\s*\/?>/, file);
        assert.match(html, /hreflang="zh-CN" href="https:\/\/www\.kikoteam\.com\/angel\/"/, file);
        assert.match(html, /hreflang="en" href="https:\/\/www\.kikoteam\.com\/en\/angel\/"/, file);
        assert.match(html, /href="\/login"/, file);
        assert.match(html, /href="\/en\/angel\/"/, file);
      } else if (file === enAngelPath) {
        assert.match(html, /<html lang="en">/, file);
        assert.match(html, /<link rel="canonical" href="https:\/\/www\.kikoteam\.com\/en\/angel\/"\s*\/?>/, file);
        assert.match(html, /hreflang="zh-CN" href="https:\/\/www\.kikoteam\.com\/angel\/"/, file);
        assert.match(html, /hreflang="en" href="https:\/\/www\.kikoteam\.com\/en\/angel\/"/, file);
        assert.match(html, /href="\/login\?lang=en"/, file);
        assert.match(html, /href="\/angel\/"/, file);
      } else {
        assert.match(html, /<link rel="alternate" type="text\/markdown"/, file);
        assert.match(html, /class="k-lang-switch"[^>]*>(?:EN|中文)<\/a>/, `missing language switcher label in ${file}`);
      }
    }

    // Verify EN pages route auth CTAs with ?lang=en and localize inline SVG blog diagrams.
    const enComparePost = await fs.readFile(path.join(tmpOut, 'en/blog/coze-dify-betteryeah-vs-kiko/index.html'), 'utf8');
    assert.match(enComparePost, /href="\/login\?lang=en"/);
    assert.match(enComparePost, /href="\/register\?lang=en"/);
    assert.match(enComparePost, /KIKO · Role AI Employees/);
    assert.equal(enComparePost.includes('岗位型 AI 员工'), false);

    // Verify bidirectional hreflang on public template marketplace pages.
    const zhTplDetail = await fs.readFile(path.join(tmpOut, 'templates/business-analyst/index.html'), 'utf8');
    assert.match(zhTplDetail, /hreflang="zh-CN" href="https:\/\/www\.kikoteam\.com\/templates\/business-analyst\/"/);
    assert.match(zhTplDetail, /hreflang="en" href="https:\/\/www\.kikoteam\.com\/en\/templates\/business-analyst\/"/);
    assert.match(zhTplDetail, /"@type": "SoftwareApplication"/);
    const enTplDetail = await fs.readFile(path.join(tmpOut, 'en/templates/business-analyst/index.html'), 'utf8');
    assert.match(enTplDetail, /Business Data Analyst/);
    assert.match(enTplDetail, /href="\/login\?lang=en"/);

    // If running inside full repo checkout (not Docker web-only build), verify root landing pages match web/content copies.
    for (const [rootName, webRel] of [
      ['landing.html', path.join('content', 'zh', 'landing.html')],
      ['landing.en.html', path.join('content', 'en', 'landing.html')],
    ]) {
      const repoLanding = path.resolve(webRoot, '..', rootName);
      try {
        const rootCopy = await fs.readFile(repoLanding, 'utf8');
        const webCopy = await fs.readFile(path.join(webRoot, webRel), 'utf8');
        assert.equal(webCopy, rootCopy, `web/${webRel} is out of sync with ${rootName}`);
      } catch (err) {
        if (!err || err.code !== 'ENOENT') throw err;
      }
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
    assert.equal(locCount, res.pagesCount + 8 + 2 + res.counts.templates * 2); // /, /en/, /angel/, /en/angel/, 4 docs/blog indexes, 2 template indexes, 14 template details, all articles
    assert.match(sitemap, /xmlns:xhtml="http:\/\/www\.w3\.org\/1999\/xhtml"/);
    assert.match(sitemap, /https:\/\/www\.kikoteam\.com\/en\//);
    assert.match(sitemap, /https:\/\/www\.kikoteam\.com\/angel\//);
    assert.match(sitemap, /https:\/\/www\.kikoteam\.com\/en\/angel\//);
    assert.match(sitemap, /https:\/\/www\.kikoteam\.com\/templates\/business-analyst\//);
    assert.match(sitemap, /https:\/\/www\.kikoteam\.com\/en\/templates\/business-analyst\//);
    assert.match(sitemap, /https:\/\/www\.kikoteam\.com\/en\/blog\/enterprise-ai-employee-platform-guide\//);

    // Verify RSS feeds list posts.
    const zhRss = await fs.readFile(path.join(tmpOut, 'blog/rss.xml'), 'utf8');
    assert.equal((zhRss.match(/<item>/g) || []).length, res.counts.zhPosts);
    const enRss = await fs.readFile(path.join(tmpOut, 'en/blog/rss.xml'), 'utf8');
    assert.equal((enRss.match(/<item>/g) || []).length, res.counts.enPosts);

    // Verify llms.txt references docs, blog, en pages, and .md mirrors.
    const llms = await fs.readFile(path.join(tmpOut, 'llms.txt'), 'utf8');
    assert.match(llms, /https:\/\/www\.kikoteam\.com\/en\//);
    assert.match(llms, /https:\/\/www\.kikoteam\.com\/angel\//);
    assert.match(llms, /https:\/\/www\.kikoteam\.com\/en\/angel\//);
    assert.match(llms, /https:\/\/www\.kikoteam\.com\/templates\//);
    assert.match(llms, /https:\/\/www\.kikoteam\.com\/en\/templates\//);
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
