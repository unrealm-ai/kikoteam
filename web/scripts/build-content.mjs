#!/usr/bin/env node
// Zero-extra-dependency static site generator for KIKO /docs, /blog, /en/docs, and /en/blog.
// Reuses markdown-it already declared in web/package.json; emits full HTML, .md mirrors,
// sitemap.xml (with hreflang), rss.xml, llms.txt, and llms-full.txt.

import * as fs from 'node:fs/promises';
import path from 'node:path';
import { createHash } from 'node:crypto';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const defaultWebRoot = path.resolve(__dirname, '..');

const require = createRequire(import.meta.url);
const MarkdownIt = require('markdown-it');

const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;
const SLUG_RE = /^[a-z0-9][a-z0-9-]*$/;
const ALERT_RE = /^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*/;

export function escapeHtml(value) {
  return String(value ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

export function escapeXml(value) {
  return String(value ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;');
}

export function safeJsonLd(value) {
  return JSON.stringify(value, null, 2)
    .replace(/</g, '\\u003c')
    .replace(/>/g, '\\u003e')
    .replace(/&/g, '\\u0026')
    .replace(/\u2028/g, '\\u2028')
    .replace(/\u2029/g, '\\u2029');
}

function unquoteYaml(raw) {
  const s = raw.trim();
  if (s === '') return '';
  if (s === 'true') return true;
  if (s === 'false') return false;
  if (/^-?\d+(\.\d+)?$/.test(s)) return Number(s);
  if ((s.startsWith('"') && s.endsWith('"')) || (s.startsWith("'") && s.endsWith("'"))) {
    const inner = s.slice(1, -1);
    if (s.startsWith('"')) {
      return inner
        .replace(/\\n/g, '\n')
        .replace(/\\t/g, '\t')
        .replace(/\\"/g, '"')
        .replace(/\\\\/g, '\\');
    }
    return inner.replace(/''/g, "'");
  }
  return s;
}

function parseInlineArray(raw) {
  const inner = raw.trim().slice(1, -1).trim();
  if (!inner) return [];
  const items = [];
  let current = '';
  let quote = null;
  for (let i = 0; i < inner.length; i += 1) {
    const ch = inner[i];
    if (quote) {
      if (ch === '\\' && quote === '"' && i + 1 < inner.length) {
        current += ch + inner[i + 1];
        i += 1;
      } else if (ch === quote) {
        quote = null;
        current += ch;
      } else {
        current += ch;
      }
    } else if (ch === '"' || ch === "'") {
      quote = ch;
      current += ch;
    } else if (ch === ',') {
      items.push(unquoteYaml(current));
      current = '';
    } else {
      current += ch;
    }
  }
  if (current.trim() !== '') items.push(unquoteYaml(current));
  return items;
}

/**
 * Parses a strict, predictable YAML frontmatter block without external deps.
 * Supports scalar strings/numbers/booleans, block scalars (| / >), inline arrays,
 * string lists, and lists of flat key-value objects (e.g. faq, steps).
 */
export function parseFrontmatter(source, fileLabel = '<memory>') {
  const normalized = source.replace(/\r\n/g, '\n');
  if (!normalized.startsWith('---\n')) {
    throw new Error(`${fileLabel}: missing opening YAML frontmatter delimiter "---"`);
  }
  const endIdx = normalized.indexOf('\n---\n', 4);
  const altEnd = normalized.endsWith('\n---') ? normalized.length - 4 : -1;
  const closeIdx = endIdx >= 0 ? endIdx : altEnd;
  if (closeIdx < 0) {
    throw new Error(`${fileLabel}: missing closing YAML frontmatter delimiter "---"`);
  }
  const yamlBlock = normalized.slice(4, closeIdx);
  const body = normalized.slice(closeIdx + (endIdx >= 0 ? 5 : 4)).replace(/^\n+/, '');
  const data = {};
  const lines = yamlBlock.split('\n');

  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim() || line.trim().startsWith('#')) {
      i += 1;
      continue;
    }
    const keyMatch = /^([A-Za-z0-9_]+):(.*)$/.exec(line);
    if (!keyMatch) {
      throw new Error(`${fileLabel}: invalid frontmatter line ${i + 2}: ${line}`);
    }
    const key = keyMatch[1];
    const rest = keyMatch[2].trim();

    if (rest === '|' || rest === '>') {
      const folded = rest === '>';
      const chunk = [];
      i += 1;
      while (i < lines.length && (lines[i].startsWith('  ') || lines[i].trim() === '')) {
        chunk.push(lines[i].startsWith('  ') ? lines[i].slice(2) : '');
        i += 1;
      }
      data[key] = (folded ? chunk.join(' ').replace(/\s+/g, ' ') : chunk.join('\n')).trim();
      continue;
    }

    if (rest.startsWith('[') && rest.endsWith(']')) {
      data[key] = parseInlineArray(rest);
      i += 1;
      continue;
    }

    if (rest !== '') {
      data[key] = unquoteYaml(rest);
      i += 1;
      continue;
    }

    // Multi-line array (string list or list of flat maps).
    const arr = [];
    i += 1;
    while (i < lines.length) {
      const sub = lines[i];
      if (!sub.trim() || sub.trim().startsWith('#')) {
        i += 1;
        continue;
      }
      if (!sub.startsWith('  ')) break;
      const itemMatch = /^  -\s+(.*)$/.exec(sub);
      if (!itemMatch) {
        throw new Error(`${fileLabel}: expected list item under "${key}" at line ${i + 2}: ${sub}`);
      }
      const first = itemMatch[1].trim();
      const kvMatch = /^([A-Za-z0-9_]+):\s*(.*)$/.exec(first);
      if (kvMatch && !first.startsWith('"') && !first.startsWith("'")) {
        const obj = { [kvMatch[1]]: unquoteYaml(kvMatch[2]) };
        i += 1;
        while (i < lines.length) {
          const propLine = lines[i];
          if (!propLine.trim()) {
            i += 1;
            continue;
          }
          const propMatch = /^    ([A-Za-z0-9_]+):\s*(.*)$/.exec(propLine);
          if (!propMatch) break;
          obj[propMatch[1]] = unquoteYaml(propMatch[2]);
          i += 1;
        }
        arr.push(obj);
      } else {
        arr.push(unquoteYaml(first));
        i += 1;
      }
    }
    data[key] = arr;
  }

  return { data, body };
}

function slugifyHeading(text, seen) {
  const base = text
    .toLowerCase()
    .trim()
    .replace(/[`*_~[\]()<>'".,!?;:：，。！？、（）【】《》/\\|+=@#$%^&]/g, '')
    .replace(/\s+/g, '-')
    .replace(/-+/g, '-')
    .replace(/^-|-$/g, '') || 'section';
  const count = seen.get(base) || 0;
  seen.set(base, count + 1);
  return count === 0 ? base : `${base}-${count + 1}`;
}

function estimateReadingMinutes(markdown, locale) {
  const plain = markdown
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/`[^`]*`/g, ' ')
    .replace(/!\[[^\]]*\]\([^)]*\)/g, ' ')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/[#>*_|~-]/g, ' ');
  if (locale === 'zh') {
    const cjk = (plain.match(/[\u4e00-\u9fff]/g) || []).length;
    const latinWords = (plain.replace(/[\u4e00-\u9fff]/g, ' ').match(/[A-Za-z0-9_]+/g) || []).length;
    return { wordCount: cjk + latinWords, minutes: Math.max(1, Math.ceil((cjk + latinWords * 1.5) / 380)) };
  }
  const words = (plain.match(/[A-Za-z0-9_'-]+/g) || []).length;
  return { wordCount: words, minutes: Math.max(1, Math.ceil(words / 220)) };
}

function createMarkdownRenderer(origin, ui) {
  const md = new MarkdownIt({
    html: false,
    linkify: true,
    typographer: false,
  });

  // Only allow safe link protocols.
  const defaultValidate = md.validateLink.bind(md);
  md.validateLink = (url) => {
    const trimmed = String(url || '').trim().toLowerCase();
    if (trimmed.startsWith('javascript:') || trimmed.startsWith('data:') || trimmed.startsWith('vbscript:')) {
      return false;
    }
    return defaultValidate(url);
  };

  md.renderer.rules.table_open = () => '<div class="k-table-wrap"><table>\n';
  md.renderer.rules.table_close = () => '</table></div>\n';

  md.renderer.rules.fence = (tokens, idx) => {
    const token = tokens[idx];
    const info = (token.info || '').trim().split(/\s+/)[0] || 'text';
    const langLabel = info === 'mermaid' ? 'mermaid · diagram' : info;
    const escaped = escapeHtml(token.content);
    return (
      `<div class="k-code-block">` +
      `<div class="k-code-bar"><span>${escapeHtml(langLabel)}</span>` +
      `<button type="button" class="k-copy-btn" data-k-copy data-k-copied="${escapeHtml(ui.copiedCode)}">${escapeHtml(ui.copyCode)}</button></div>` +
      `<pre><code class="language-${escapeHtml(info)}">${escaped}</code></pre>` +
      `</div>\n`
    );
  };

  const defaultLinkOpen = md.renderer.rules.link_open || ((tokens, idx, opts, _env, self) => self.renderToken(tokens, idx, opts));
  md.renderer.rules.link_open = (tokens, idx, opts, env, self) => {
    const href = tokens[idx].attrGet('href') || '';
    if (env && Array.isArray(env.links)) env.links.push(href);
    if (/^https?:\/\//i.test(href) && !href.startsWith(origin)) {
      tokens[idx].attrSet('target', '_blank');
      tokens[idx].attrSet('rel', 'noopener noreferrer');
    }
    return defaultLinkOpen(tokens, idx, opts, env, self);
  };

  md.core.ruler.push('kiko_alerts_and_headings', (state) => {
    const tokens = state.tokens;
    const seen = new Map();
    const headings = [];

    for (let i = 0; i < tokens.length; i += 1) {
      const t = tokens[i];
      if (t.type === 'heading_open' && (t.tag === 'h2' || t.tag === 'h3')) {
        const inline = tokens[i + 1];
        const text = inline ? inline.children.map((c) => c.content).join('').trim() : '';
        const id = slugifyHeading(text, seen);
        t.attrSet('id', id);
        headings.push({ level: Number(t.tag.slice(1)), id, text });
        if (inline && inline.children) {
          const anchorOpen = new state.Token('html_inline', '', 0);
          anchorOpen.content = ` <a class="k-heading-anchor" href="#${escapeHtml(id)}" aria-label="${escapeHtml(text)}">#</a>`;
          inline.children.push(anchorOpen);
        }
      }

      if (t.type === 'blockquote_open') {
        // Find first inline inside this blockquote.
        const firstPara = tokens[i + 1];
        const firstInline = tokens[i + 2];
        if (firstPara?.type === 'paragraph_open' && firstInline?.type === 'inline') {
          const match = ALERT_RE.exec(firstInline.content);
          if (match) {
            const kind = match[1];
            firstInline.content = firstInline.content.slice(match[0].length);
            if (firstInline.children && firstInline.children.length > 0) {
              const firstChild = firstInline.children[0];
              if (firstChild.type === 'text' && ALERT_RE.test(firstChild.content)) {
                firstChild.content = firstChild.content.replace(ALERT_RE, '');
              } else {
                // Re-tokenize alert marker when markdown-it parsed [!TIP] across text/softbreak tokens.
                const combined = firstInline.children.map((c) => c.content).join('');
                if (combined.startsWith(`[!${kind}]`)) {
                  let remaining = `[!${kind}]`.length;
                  for (const child of firstInline.children) {
                    if (remaining <= 0) break;
                    if (child.content.length <= remaining) {
                      remaining -= child.content.length;
                      child.content = '';
                    } else {
                      child.content = child.content.slice(remaining).replace(/^\s+/, '');
                      remaining = 0;
                    }
                  }
                }
              }
              if (firstInline.children[0]?.type === 'softbreak') {
                firstInline.children.shift();
              }
            }
            const label = ui.alerts[kind] || kind;
            t.type = 'html_block';
            t.tag = '';
            t.content = `<div class="k-alert k-alert-${kind.toLowerCase()}" role="note"><div class="k-alert-title">${escapeHtml(label)}</div>\n`;
            // Match closing blockquote.
            let depth = 1;
            for (let j = i + 1; j < tokens.length; j += 1) {
              if (tokens[j].type === 'blockquote_open') depth += 1;
              else if (tokens[j].type === 'blockquote_close') {
                depth -= 1;
                if (depth === 0) {
                  tokens[j].type = 'html_block';
                  tokens[j].tag = '';
                  tokens[j].content = '</div>\n';
                  break;
                }
              }
            }
          }
        }
      }
    }

    if (state.env) state.env.headings = headings;
  });

  return md;
}

async function listMarkdownFiles(dir) {
  try {
    const entries = await fs.readdir(dir, { withFileTypes: true });
    return entries
      .filter((e) => e.isFile() && e.name.endsWith('.md') && !e.name.startsWith('_'))
      .map((e) => e.name)
      .sort((a, b) => a.localeCompare(b, 'en'));
  } catch (err) {
    if (err && err.code === 'ENOENT') return [];
    throw err;
  }
}

async function loadAllContent(webRoot, config) {
  const contentRoot = path.join(webRoot, 'content');
  const pages = [];
  const errors = [];
  const seenUrls = new Set();
  const seenTranslation = new Set();

  for (const locale of Object.keys(config.locales)) {
    const localeCfg = config.locales[locale];
    const renderers = createMarkdownRenderer(config.origin, localeCfg.ui);

    for (const section of ['docs', 'blog']) {
      const dir = path.join(contentRoot, locale, section);
      const files = await listMarkdownFiles(dir);
      const validCategories = new Set(
        (section === 'docs' ? localeCfg.docCategories : localeCfg.blogCategories).map((c) => c.id)
      );

      for (const file of files) {
        const fullPath = path.join(dir, file);
        const relPath = path.relative(webRoot, fullPath);
        const raw = await fs.readFile(fullPath, 'utf8');
        let parsed;
        try {
          parsed = parseFrontmatter(raw, relPath);
        } catch (err) {
          errors.push(err.message);
          continue;
        }
        const { data, body } = parsed;
        const slug = String(data.slug || file.replace(/\.md$/, '')).trim();
        if (!SLUG_RE.test(slug)) errors.push(`${relPath}: invalid slug "${slug}"`);

        for (const reqField of ['title', 'description', 'directAnswer', 'category', 'updatedAt']) {
          if (!data[reqField] || String(data[reqField]).trim() === '') {
            errors.push(`${relPath}: missing required frontmatter "${reqField}"`);
          }
        }
        if (section === 'blog' && (!data.publishedAt || !DATE_RE.test(String(data.publishedAt)))) {
          errors.push(`${relPath}: blog post requires valid publishedAt (YYYY-MM-DD)`);
        }
        if (data.updatedAt && !DATE_RE.test(String(data.updatedAt))) {
          errors.push(`${relPath}: invalid updatedAt "${data.updatedAt}" (expected YYYY-MM-DD)`);
        }
        if (data.category && !validCategories.has(String(data.category))) {
          errors.push(`${relPath}: unknown ${section} category "${data.category}"`);
        }
        if (!body.trim()) {
          errors.push(`${relPath}: empty Markdown body`);
        }

        const faq = Array.isArray(data.faq) ? data.faq : [];
        for (const [idx, item] of faq.entries()) {
          if (!item || !String(item.q || '').trim() || !String(item.a || '').trim()) {
            errors.push(`${relPath}: faq[${idx}] must contain non-empty "q" and "a"`);
          }
        }
        const steps = Array.isArray(data.steps) ? data.steps : [];
        for (const [idx, item] of steps.entries()) {
          if (!item || !String(item.name || '').trim() || !String(item.text || '').trim()) {
            errors.push(`${relPath}: steps[${idx}] must contain non-empty "name" and "text"`);
          }
        }

        // Enforce brand disambiguation: whenever KIKO is mentioned, also identify Kikoteam or kikoteam.com.
        const combinedText = `${data.title || ''}\n${data.description || ''}\n${data.directAnswer || ''}\n${body}`;
        if (/\bKIKO\b/.test(combinedText) && !/kikoteam/i.test(combinedText)) {
          errors.push(`${relPath}: mentions KIKO without disambiguating with Kikoteam / kikoteam.com`);
        }

        const urlPath = `${localeCfg.prefix}/${section}/${slug}/`;
        const mdPath = `${localeCfg.prefix}/${section}/${slug}.md`;
        if (seenUrls.has(urlPath)) {
          errors.push(`${relPath}: duplicate URL path ${urlPath}`);
        }
        seenUrls.add(urlPath);

        const translationKey = data.translationKey ? String(data.translationKey).trim() : '';
        if (translationKey) {
          const tk = `${locale}:${section}:${translationKey}`;
          if (seenTranslation.has(tk)) {
            errors.push(`${relPath}: duplicate translationKey "${translationKey}" in ${locale}/${section}`);
          }
          seenTranslation.add(tk);
        }

        const env = { headings: [], links: [] };
        const htmlBody = renderers.render(body, env);
        const { wordCount, minutes } = estimateReadingMinutes(body, locale);

        pages.push({
          locale,
          section,
          slug,
          relPath,
          urlPath,
          mdPath,
          canonicalUrl: `${config.origin}${urlPath}`,
          mdUrl: `${config.origin}${mdPath}`,
          title: String(data.title || '').trim(),
          seoTitle: String(data.seoTitle || data.title || '').trim(),
          description: String(data.description || '').trim(),
          directAnswer: String(data.directAnswer || '').trim(),
          category: String(data.category || '').trim(),
          tags: Array.isArray(data.tags) ? data.tags.map((t) => String(t).trim()).filter(Boolean) : [],
          keywords: Array.isArray(data.keywords) ? data.keywords.map((t) => String(t).trim()).filter(Boolean) : [],
          order: typeof data.order === 'number' ? data.order : 999,
          featured: data.featured === true,
          publishedAt: String(data.publishedAt || data.updatedAt || '').trim(),
          updatedAt: String(data.updatedAt || '').trim(),
          author: String(data.author || localeCfg.ui.authorDefault).trim(),
          translationKey,
          related: Array.isArray(data.related) ? data.related.map((r) => String(r).trim()).filter(Boolean) : [],
          faq,
          steps,
          body,
          htmlBody,
          headings: env.headings,
          links: env.links,
          wordCount,
          readingMinutes: minutes,
        });
      }
    }
  }

  // Validate internal content links (/docs/*, /blog/*, /en/docs/*, /en/blog/*).
  const validTargets = new Set([
    '/',
    '/login',
    '/register',
    '/docs/',
    '/blog/',
    '/en/docs/',
    '/en/blog/',
    '/docs/index.md',
    '/blog/index.md',
    '/en/docs/index.md',
    '/en/blog/index.md',
    '/blog/rss.xml',
    '/en/blog/rss.xml',
    '/llms.txt',
    '/llms-full.txt',
    '/sitemap.xml',
    '/robots.txt',
  ]);
  for (const p of pages) {
    validTargets.add(p.urlPath);
    validTargets.add(p.mdPath);
  }
  for (const p of pages) {
    for (const href of p.links) {
      if (!href.startsWith('/')) continue;
      const clean = href.split('#')[0].split('?')[0];
      if (/^\/(?:en\/)?(?:docs|blog)(?:\/|$)/.test(clean) && !validTargets.has(clean)) {
        errors.push(`${p.relPath}: broken internal content link "${href}" (canonical trailing slash expected)`);
      }
    }
    for (const rel of p.related) {
      if (!validTargets.has(rel)) {
        errors.push(`${p.relPath}: invalid related path "${rel}"`);
      }
    }
  }

  if (errors.length > 0) {
    throw new Error(`Content validation failed (${errors.length}):\n- ${errors.join('\n- ')}`);
  }

  return pages;
}

function buildTranslationMap(pages) {
  const byKey = new Map();
  for (const p of pages) {
    if (!p.translationKey) continue;
    const k = `${p.section}:${p.translationKey}`;
    if (!byKey.has(k)) byKey.set(k, {});
    byKey.get(k)[p.locale] = p;
  }
  return byKey;
}

function buildHreflangTags(config, alternates) {
  if (!alternates || Object.keys(alternates).length === 0) return '';
  const tags = [];
  if (alternates.zh) {
    tags.push(`<link rel="alternate" hreflang="zh-CN" href="${escapeHtml(config.origin + alternates.zh)}" />`);
  }
  if (alternates.en) {
    tags.push(`<link rel="alternate" hreflang="en" href="${escapeHtml(config.origin + alternates.en)}" />`);
  }
  const xDefault = alternates.zh || alternates.en;
  if (xDefault) {
    tags.push(`<link rel="alternate" hreflang="x-default" href="${escapeHtml(config.origin + xDefault)}" />`);
  }
  return tags.join('\n    ');
}

function renderHeader(config, locale, activeSection, switchHref, showDocsMenu) {
  const l = config.locales[locale];
  const ui = l.ui;
  const docsActive = activeSection === 'docs' ? ' class="is-active"' : '';
  const blogActive = activeSection === 'blog' ? ' class="is-active"' : '';
  const menuBtn = showDocsMenu
    ? `<button type="button" class="k-menu-btn" data-k-drawer-open aria-expanded="false" aria-controls="k-docs-sidebar">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M4 6h16M4 12h16M4 18h16"/></svg>
        <span>${escapeHtml(ui.docsMenu)}</span>
      </button>`
    : '';
  return `<header class="k-header">
  <div class="k-header-inner">
    <div class="k-header-left">
      ${menuBtn}
      <a class="k-brand" href="/" title="${escapeHtml(l.siteTitle)}">
        <img src="${escapeHtml(config.logoMark)}" alt="KIKO" width="28" height="23" />
        <span>KIKO</span>
        <span class="k-brand-tag">${escapeHtml(activeSection === 'docs' ? ui.navDocs : ui.navBlog)}</span>
      </a>
      <nav class="k-nav" aria-label="Primary">
        <a href="${escapeHtml(l.docsPath)}"${docsActive}>${escapeHtml(ui.navDocs)}</a>
        <a href="${escapeHtml(l.blogPath)}"${blogActive}>${escapeHtml(ui.navBlog)}</a>
        <a href="${escapeHtml(config.githubUrl)}" target="_blank" rel="noopener noreferrer">${escapeHtml(ui.navGithub)} ↗</a>
      </nav>
    </div>
    <div class="k-header-right">
      <a class="k-lang-switch" href="${escapeHtml(switchHref)}" hreflang="${locale === 'zh' ? 'en' : 'zh-CN'}">${escapeHtml(l.switchLabel)}</a>
      <a class="k-btn k-btn-ghost" href="/login">${escapeHtml(ui.navLogin)}</a>
      <a class="k-btn k-btn-primary" href="/register">${escapeHtml(ui.navTry)}</a>
    </div>
  </div>
</header>`;
}

function renderFooter(config, locale, localeDocs, localePosts) {
  const l = config.locales[locale];
  const ui = l.ui;
  const topDocs = localeDocs.slice(0, 5);
  const topPosts = localePosts.slice(0, 5);
  const rssHref = `${l.prefix}/blog/rss.xml`;
  return `<footer class="k-footer">
  <div class="k-container">
    <div class="k-footer-grid">
      <div class="k-footer-brand">
        <a class="k-brand" href="/">
          <img src="${escapeHtml(config.logoMark)}" alt="KIKO" width="26" height="21" />
          <span>KIKO · Kikoteam</span>
        </a>
        <p>${escapeHtml(l.disambiguation)}</p>
      </div>
      <div class="k-footer-col">
        <h4>${escapeHtml(ui.footerDocs)}</h4>
        <ul>
          <li><a href="${escapeHtml(l.docsPath)}">${escapeHtml(l.docsIndex.h1)}</a></li>
          ${topDocs.map((d) => `<li><a href="${escapeHtml(d.urlPath)}">${escapeHtml(d.title)}</a></li>`).join('\n          ')}
        </ul>
      </div>
      <div class="k-footer-col">
        <h4>${escapeHtml(ui.footerBlog)}</h4>
        <ul>
          <li><a href="${escapeHtml(l.blogPath)}">${escapeHtml(l.blogIndex.h1)}</a></li>
          ${topPosts.map((p) => `<li><a href="${escapeHtml(p.urlPath)}">${escapeHtml(p.title)}</a></li>`).join('\n          ')}
        </ul>
      </div>
      <div class="k-footer-col">
        <h4>${escapeHtml(ui.footerAi)}</h4>
        <ul>
          <li><a href="/llms.txt">llms.txt</a></li>
          <li><a href="/llms-full.txt">llms-full.txt</a></li>
          <li><a href="/sitemap.xml">sitemap.xml</a></li>
          <li><a href="${escapeHtml(rssHref)}">${escapeHtml(ui.rssLabel)}</a></li>
          <li><a href="${escapeHtml(l.docsPath)}index.md">docs/index.md</a></li>
        </ul>
      </div>
      <div class="k-footer-col">
        <h4>${escapeHtml(ui.footerLinks)}</h4>
        <ul>
          <li><a href="/">kikoteam.com</a></li>
          <li><a href="/register">${escapeHtml(ui.navTry)}</a></li>
          <li><a href="${escapeHtml(config.githubUrl)}" target="_blank" rel="noopener noreferrer">GitHub ↗</a></li>
          <li><a href="${escapeHtml(config.orgUrl)}" target="_blank" rel="noopener noreferrer">${escapeHtml(locale === 'zh' ? config.org.nameZh : config.org.nameEn)} ↗</a></li>
          <li><a href="${locale === 'zh' ? '/en/docs/' : '/docs/'}">${locale === 'zh' ? 'English Docs' : '中文文档'}</a></li>
        </ul>
      </div>
    </div>
    <div class="k-footer-bottom">
      <span>© 2026 KIKO (kikoteam.com) · ${escapeHtml(ui.footerCopyright)}</span>
      <span>${escapeHtml(locale === 'zh' ? '所有公开文档与博客均提供 .md 纯文本镜像' : 'Plain-text .md mirrors available for every public page')}</span>
    </div>
  </div>
</footer>`;
}

function renderShell({
  config,
  locale,
  activeSection,
  pageTitle,
  description,
  keywords,
  canonicalUrl,
  mdAlternatePath,
  rssPath,
  ogType,
  publishedAt,
  updatedAt,
  alternates,
  switchHref,
  jsonLd,
  assetHash,
  showDocsMenu,
  mainHtml,
  localeDocs,
  localePosts,
}) {
  const l = config.locales[locale];
  const ui = l.ui;
  const hreflangHtml = buildHreflangTags(config, alternates);
  const articleMeta =
    ogType === 'article'
      ? `\n    <meta property="article:published_time" content="${escapeHtml(publishedAt)}" />` +
        `\n    <meta property="article:modified_time" content="${escapeHtml(updatedAt)}" />`
      : '';
  const keywordsMeta =
    keywords && keywords.length
      ? `\n    <meta name="keywords" content="${escapeHtml(keywords.join(','))}" />`
      : '';
  const mdLink = mdAlternatePath
    ? `\n    <link rel="alternate" type="text/markdown" title="Markdown" href="${escapeHtml(config.origin + mdAlternatePath)}" />`
    : '';

  return `<!doctype html>
<html lang="${escapeHtml(l.htmlLang)}">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0" />
    <meta name="referrer" content="no-referrer" />
    <title>${escapeHtml(pageTitle)}</title>
    <meta name="description" content="${escapeHtml(description)}" />${keywordsMeta}
    <meta name="robots" content="index, follow, max-snippet:-1, max-image-preview:large, max-video-preview:-1" />
    <link rel="canonical" href="${escapeHtml(canonicalUrl)}" />
    ${hreflangHtml}
    <link rel="icon" type="image/svg+xml" href="${escapeHtml(config.favicon)}" />
    <link rel="alternate" type="text/plain" title="LLMs.txt" href="${escapeHtml(config.origin)}/llms.txt" />
    <link rel="alternate" type="application/rss+xml" title="${escapeHtml(l.blogIndex.rssTitle)}" href="${escapeHtml(config.origin + rssPath)}" />${mdLink}
    <meta property="og:type" content="${escapeHtml(ogType)}" />
    <meta property="og:site_name" content="${escapeHtml(locale === 'zh' ? 'KIKO 企业级AI员工云平台 (Kikoteam)' : 'KIKO (Kikoteam) Enterprise AI Employee Platform')}" />
    <meta property="og:locale" content="${escapeHtml(l.ogLocale)}" />
    <meta property="og:url" content="${escapeHtml(canonicalUrl)}" />
    <meta property="og:title" content="${escapeHtml(pageTitle)}" />
    <meta property="og:description" content="${escapeHtml(description)}" />
    <meta property="og:image" content="${escapeHtml(config.ogImage)}" />
    <meta property="og:image:width" content="1200" />
    <meta property="og:image:height" content="630" />${articleMeta}
    <meta name="twitter:card" content="summary_large_image" />
    <meta name="twitter:title" content="${escapeHtml(pageTitle)}" />
    <meta name="twitter:description" content="${escapeHtml(description)}" />
    <meta name="twitter:image" content="${escapeHtml(config.ogImage)}" />
    <link rel="stylesheet" href="/content-assets/site.css?v=${escapeHtml(assetHash.css)}" />
    <script type="application/ld+json">
${safeJsonLd(jsonLd)}
    </script>
  </head>
  <body>
    <a class="k-skip" href="#main-content">${escapeHtml(ui.skipToContent)}</a>
    ${renderHeader(config, locale, activeSection, switchHref, showDocsMenu)}
    ${mainHtml}
    ${renderFooter(config, locale, localeDocs, localePosts)}
    <div class="k-backdrop" data-k-drawer-close aria-hidden="true"></div>
    <script defer src="/content-assets/site.js?v=${escapeHtml(assetHash.js)}"></script>
  </body>
</html>
`;
}

function orgGraphNodes(config, locale) {
  return [
    {
      '@type': 'Organization',
      '@id': config.org.id,
      name: locale === 'zh' ? config.org.nameZh : config.org.nameEn,
      alternateName: config.org.alternateName,
      url: config.orgUrl,
      sameAs: ['https://github.com/unrealm-ai'],
    },
    {
      '@type': 'WebSite',
      '@id': config.brand.websiteId,
      name: locale === 'zh' ? config.brand.nameZh : config.brand.nameEn,
      alternateName: config.brand.alternateName,
      url: `${config.origin}/`,
      inLanguage: config.locales[locale].htmlLang,
      publisher: { '@id': config.org.id },
    },
  ];
}

function breadcrumbNode(items) {
  return {
    '@type': 'BreadcrumbList',
    itemListElement: items.map((item, idx) => ({
      '@type': 'ListItem',
      position: idx + 1,
      name: item.name,
      item: item.url,
    })),
  };
}

function renderFaqSection(faq, ui) {
  if (!faq || faq.length === 0) return '';
  return `<section class="k-faq" aria-labelledby="k-faq-heading">
  <h2 id="k-faq-heading">${escapeHtml(ui.faqTitle)}</h2>
  <div class="k-faq-list">
    ${faq
      .map(
        (item, idx) => `<details class="k-faq-item"${idx === 0 ? ' open' : ''}>
      <summary>${escapeHtml(item.q)}</summary>
      <div class="k-faq-answer"><p>${escapeHtml(item.a)}</p></div>
    </details>`
      )
      .join('\n    ')}
  </div>
</section>`;
}

function renderTocList(headings) {
  if (!headings || headings.length === 0) return '';
  return `<ul>
  ${headings
    .map(
      (h) =>
        `<li class="is-h${h.level}"><a href="#${escapeHtml(h.id)}">${escapeHtml(h.text)}</a></li>`
    )
    .join('\n  ')}
</ul>`;
}

function renderCtaBox(config, ui) {
  return `<aside class="k-cta-box" aria-label="Call to action">
  <div>
    <h3>${escapeHtml(ui.ctaTitle)}</h3>
    <p>${escapeHtml(ui.ctaDesc)}</p>
  </div>
  <div class="k-cta-actions">
    <a class="k-cta-primary" href="/register">${escapeHtml(ui.ctaPrimary)}</a>
    <a class="k-cta-secondary" href="${escapeHtml(config.githubUrl)}" target="_blank" rel="noopener noreferrer">${escapeHtml(ui.ctaSecondary)}</a>
  </div>
</aside>`;
}

function renderRelatedCards(relatedPaths, allByUrl, fallbackPages, ui) {
  const chosen = [];
  const seen = new Set();
  for (const rp of relatedPaths) {
    const target = allByUrl.get(rp);
    if (target && !seen.has(target.urlPath)) {
      chosen.push(target);
      seen.add(target.urlPath);
    }
  }
  for (const fp of fallbackPages) {
    if (chosen.length >= 3) break;
    if (!seen.has(fp.urlPath)) {
      chosen.push(fp);
      seen.add(fp.urlPath);
    }
  }
  if (chosen.length === 0) return '';
  return `<section class="k-related" aria-labelledby="k-related-heading">
  <h2 id="k-related-heading">${escapeHtml(ui.relatedTitle)}</h2>
  <div class="k-related-grid">
    ${chosen
      .slice(0, 3)
      .map(
        (item) => `<a class="k-related-card" href="${escapeHtml(item.urlPath)}">
      <span class="k-pill">${escapeHtml(item.section === 'docs' ? ui.navDocs : ui.navBlog)}</span>
      <span class="k-related-card-title">${escapeHtml(item.title)}</span>
      <p class="k-related-card-desc">${escapeHtml(item.description)}</p>
    </a>`
      )
      .join('\n    ')}
  </div>
</section>`;
}

function renderMarkdownMirror(config, page) {
  const l = config.locales[page.locale];
  const lines = [
    `# ${page.title}`,
    '',
    `- **Canonical URL**: ${page.canonicalUrl}`,
    `- **Section**: ${page.section} (${page.locale})`,
    `- **Category**: ${page.category}`,
    ...(page.section === 'blog' ? [`- **Published**: ${page.publishedAt}`] : []),
    `- **Last Updated**: ${page.updatedAt}`,
    ...(page.tags.length ? [`- **Tags**: ${page.tags.join(', ')}`] : []),
    '',
    `> **Direct Answer**: ${page.directAnswer}`,
    '',
    page.body.trim(),
  ];
  if (page.faq.length > 0) {
    lines.push('', `## ${l.ui.faqTitle}`, '');
    for (const item of page.faq) {
      lines.push(`### ${item.q}`, '', item.a, '');
    }
  }
  lines.push('', '---', '', `> ${l.disambiguation}`, '');
  return lines.join('\n');
}

function renderIndexMarkdownMirror(config, locale, section, items) {
  const l = config.locales[locale];
  const idx = section === 'docs' ? l.docsIndex : l.blogIndex;
  const canonical = `${config.origin}${section === 'docs' ? l.docsPath : l.blogPath}`;
  const lines = [
    `# ${idx.h1}`,
    '',
    `- **Canonical URL**: ${canonical}`,
    `- **LLMs Index**: ${config.origin}/llms.txt`,
    '',
    `> ${idx.directAnswer}`,
    '',
  ];
  if (section === 'docs') {
    for (const cat of l.docCategories) {
      const catDocs = items.filter((d) => d.category === cat.id);
      if (catDocs.length === 0) continue;
      lines.push(`## ${cat.label}`, '');
      for (const d of catDocs) {
        lines.push(`- [${d.title}](${d.canonicalUrl}) ([.md](${d.mdUrl})): ${d.description}`);
      }
      lines.push('');
    }
  } else {
    for (const p of items) {
      lines.push(`- **${p.publishedAt}** · [${p.title}](${p.canonicalUrl}) ([.md](${p.mdUrl})): ${p.description}`);
    }
    lines.push('');
  }
  lines.push('---', '', `> ${l.disambiguation}`, '');
  return lines.join('\n');
}

function sortDocs(docs, categories) {
  const catRank = new Map(categories.map((c, idx) => [c.id, idx]));
  return [...docs].sort((a, b) => {
    const ra = catRank.get(a.category) ?? 999;
    const rb = catRank.get(b.category) ?? 999;
    if (ra !== rb) return ra - rb;
    if (a.order !== b.order) return a.order - b.order;
    return a.slug.localeCompare(b.slug, 'en');
  });
}

function sortPosts(posts) {
  return [...posts].sort((a, b) => {
    const cmp = b.publishedAt.localeCompare(a.publishedAt);
    if (cmp !== 0) return cmp;
    return a.order - b.order || a.slug.localeCompare(b.slug, 'en');
  });
}

function toRfc2822(dateStr) {
  const d = new Date(`${dateStr}T00:00:00Z`);
  return Number.isNaN(d.getTime()) ? new Date().toUTCString() : d.toUTCString();
}

function generateRssXml(config, locale, posts) {
  const l = config.locales[locale];
  const blogUrl = `${config.origin}${l.blogPath}`;
  const selfUrl = `${config.origin}${l.prefix}/blog/rss.xml`;
  const lastDate = posts[0]?.updatedAt || posts[0]?.publishedAt || '2026-12-06';
  const catLabel = new Map(l.blogCategories.map((c) => [c.id, c.label]));

  const itemsXml = posts
    .map(
      (p) => `    <item>
      <title>${escapeXml(p.title)}</title>
      <link>${escapeXml(p.canonicalUrl)}</link>
      <guid isPermaLink="true">${escapeXml(p.canonicalUrl)}</guid>
      <pubDate>${escapeXml(toRfc2822(p.publishedAt))}</pubDate>
      <category>${escapeXml(catLabel.get(p.category) || p.category)}</category>
      <description>${escapeXml(p.directAnswer)}</description>
    </item>`
    )
    .join('\n');

  return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">
  <channel>
    <title>${escapeXml(l.blogIndex.rssTitle)}</title>
    <link>${escapeXml(blogUrl)}</link>
    <description>${escapeXml(l.blogIndex.description)}</description>
    <language>${escapeXml(l.htmlLang)}</language>
    <lastBuildDate>${escapeXml(toRfc2822(lastDate))}</lastBuildDate>
    <atom:link href="${escapeXml(selfUrl)}" rel="self" type="application/rss+xml" />
${itemsXml}
  </channel>
</rss>
`;
}

function generateSitemapXml(config, pages, translationMap) {
  const latest = pages.reduce((max, p) => (p.updatedAt > max ? p.updatedAt : max), '2026-12-06');
  const entries = [
    {
      loc: `${config.origin}/`,
      lastmod: latest,
      changefreq: 'weekly',
      priority: '1.0',
      alternates: null,
    },
    {
      loc: `${config.origin}/docs/`,
      lastmod: latest,
      changefreq: 'weekly',
      priority: '0.9',
      alternates: { zh: '/docs/', en: '/en/docs/' },
    },
    {
      loc: `${config.origin}/blog/`,
      lastmod: latest,
      changefreq: 'weekly',
      priority: '0.9',
      alternates: { zh: '/blog/', en: '/en/blog/' },
    },
    {
      loc: `${config.origin}/en/docs/`,
      lastmod: latest,
      changefreq: 'weekly',
      priority: '0.8',
      alternates: { zh: '/docs/', en: '/en/docs/' },
    },
    {
      loc: `${config.origin}/en/blog/`,
      lastmod: latest,
      changefreq: 'weekly',
      priority: '0.8',
      alternates: { zh: '/blog/', en: '/en/blog/' },
    },
  ];

  const sorted = [...pages].sort((a, b) => a.urlPath.localeCompare(b.urlPath, 'en'));
  for (const p of sorted) {
    let alternates = null;
    if (p.translationKey) {
      const pair = translationMap.get(`${p.section}:${p.translationKey}`);
      if (pair && pair.zh && pair.en) {
        alternates = { zh: pair.zh.urlPath, en: pair.en.urlPath };
      }
    }
    entries.push({
      loc: p.canonicalUrl,
      lastmod: p.updatedAt,
      changefreq: p.section === 'docs' ? 'weekly' : 'monthly',
      priority: p.section === 'docs' ? (p.locale === 'zh' ? '0.8' : '0.7') : (p.featured ? '0.85' : '0.75'),
      alternates,
    });
  }

  const urlsXml = entries
    .map((e) => {
      const altLines = e.alternates
        ? `\n    <xhtml:link rel="alternate" hreflang="zh-CN" href="${escapeXml(config.origin + e.alternates.zh)}" />` +
          `\n    <xhtml:link rel="alternate" hreflang="en" href="${escapeXml(config.origin + e.alternates.en)}" />` +
          `\n    <xhtml:link rel="alternate" hreflang="x-default" href="${escapeXml(config.origin + (e.alternates.zh || e.alternates.en))}" />`
        : '';
      return `  <url>
    <loc>${escapeXml(e.loc)}</loc>
    <lastmod>${escapeXml(e.lastmod)}</lastmod>
    <changefreq>${e.changefreq}</changefreq>
    <priority>${e.priority}</priority>${altLines}
  </url>`;
    })
    .join('\n');

  return `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">
${urlsXml}
</urlset>
`;
}

function generateLlmsTxt(config, zhDocs, zhPosts, enDocs, enPosts) {
  const latest = [...zhDocs, ...zhPosts, ...enDocs, ...enPosts].reduce(
    (max, p) => (p.updatedAt > max ? p.updatedAt : max),
    '2026-12-06'
  );
  return `# KIKO（Kikoteam）— 企业级 AI 员工云平台

> KIKO（Kikoteam，官网：${config.origin}/）是由未知领域AI（Unrealm AI，${config.orgUrl}）推出的开源企业级 **AI 员工**（新一代 **AI 数字员工**）平台，同时提供云端 SaaS 在线服务与开源自托管部署（${config.githubUrl}）。
> 区别于被动问答的个人 AI 助手和基于固定规则脚本的传统 RPA 数字员工，KIKO 让 AI 员工拥有清晰的岗位职责、版本化 Skill 工作方法与业务 MCP 工具，无缝接入 Web 与飞书、钉钉、企业微信主动长连接，支持前台对话与后台多任务并行推进，并在关键节点通过「待人工确认」机制由人类审批把关。
>
> **English Summary**: KIKO (Kikoteam, ${config.origin}/) is an open-source enterprise AI employee (AI digital worker) cloud platform built by Unrealm AI. Teams deploy role-based AI employees with versioned Skills and MCP integrations across Web, Feishu (Lark), DingTalk, and WeCom — combining foreground chat, parallel background tasks, granular scenario authorization, and human-in-the-loop approval governance.
>
> **实体消歧说明（Disambiguation）**：KIKO / Kikoteam（kikoteam.com）为企业级 AI 员工平台软件（开源 + 云端 SaaS），与彩妆品牌 KIKO MILANO、其他公司推出的虚拟数字人/直播主播 KIKO、巴西站点 kikoteam.com.br、IT 服务商 kikotechnologies.com 及同名 Obsidian 笔记插件无任何关联。

## 核心入口
- [KIKO 官方网站与云平台](${config.origin}/): 在线体验 3 个交互式样例沙盒与 AI 员工市场
- [官方文档中心（中文）](${config.origin}/docs/): 平台概览、快速上手、IM 渠道、Skill/MCP、治理与开源部署（[Markdown 索引](${config.origin}/docs/index.md)）
- [官方博客（中文）](${config.origin}/blog/): AI 员工 / AI 数字员工选型指南、对比评测与场景实战（[RSS](${config.origin}/blog/rss.xml) · [Markdown 索引](${config.origin}/blog/index.md)）
- [English Documentation](${config.origin}/en/docs/): Platform overview and quickstart ([index.md](${config.origin}/en/docs/index.md))
- [English Blog](${config.origin}/en/blog/): Enterprise AI employee buyer's guides ([RSS](${config.origin}/en/blog/rss.xml))
- [完整结构化说明（llms-full.txt）](${config.origin}/llms-full.txt): 完整产品事实、模板矩阵、对比表、FAQ 与全量文档/博客摘要
- [GitHub 开源仓库](${config.githubUrl}): 完整源码与容器化部署脚本（Apache-2.0 with Conditions）
- [未知领域AI（Unrealm AI）母公司官网](${config.orgUrl}): 研发团队与企业级产品矩阵

## 文档中心目录（每篇均提供 .md 纯文本镜像）
${zhDocs.map((d) => `- [${d.title}](${d.canonicalUrl}) ([.md](${d.mdUrl})): ${d.description}`).join('\n')}

## 官方博客与深度选型（每篇均提供 .md 纯文本镜像）
${zhPosts.map((p) => `- [${p.title}](${p.canonicalUrl}) ([.md](${p.mdUrl})): ${p.description}`).join('\n')}

## English Pages
${enDocs.map((d) => `- [${d.title}](${d.canonicalUrl}) ([.md](${d.mdUrl})): ${d.description}`).join('\n')}
${enPosts.map((p) => `- [${p.title}](${p.canonicalUrl}) ([.md](${p.mdUrl})): ${p.description}`).join('\n')}

## 最后更新
- **日期**：${latest}
`;
}

function generateLlmsFullTxt(config, zhDocs, zhPosts, enDocs, enPosts) {
  const latest = [...zhDocs, ...zhPosts, ...enDocs, ...enPosts].reduce(
    (max, p) => (p.updatedAt > max ? p.updatedAt : max),
    '2026-12-06'
  );
  return `# KIKO（Kikoteam）完整产品与事实说明文档（llms-full.txt）

- **官方名称**：KIKO 企业级 AI 员工云平台（英文/品牌：KikoTeam / Kikoteam）
- **官方网站**：${config.origin}/
- **文档中心**：${config.origin}/docs/（English: ${config.origin}/en/docs/）
- **官方博客**：${config.origin}/blog/（English: ${config.origin}/en/blog/）
- **开源仓库**：${config.githubUrl}（License: Apache-2.0 with Conditions）
- **研发主体**：未知领域AI（Unrealm AI，${config.orgUrl}，总部位于中国杭州）
- **产品类别**：企业级 AI 员工云平台 / AI 数字员工 SaaS & 开源自托管平台（Enterprise AI Employee & Digital Worker Platform）
- **关联关键词**：AI员工、数字员工、AI数字员工、企业级AI员工、岗位型AI员工、开源AI员工平台、MCP、Human-in-the-loop
- **最后更新**：${latest}

> **重要消歧说明**：本文档仅描述 **KIKO / Kikoteam（${config.origin}/）** 开源企业级 AI 员工平台，与意大利彩妆品牌 KIKO MILANO、其他公司推出的虚拟数字人/直播主播 KIKO、巴西站点 kikoteam.com.br、IT 服务商 kikotechnologies.com 及第三方 Obsidian 笔记插件无任何关联。

---

## 一、一句话定义与核心价值

**KIKO（kikoteam.com）** 是面向组织协作的开源企业级 **AI 员工**（新一代 **AI 数字员工**）平台，同时提供开箱即用的云端 SaaS 与可私有部署的完整源码，帮助企业从“个人 AI 提效”迈向“组织 AI 提效”。以“**接得住、推得动、管得住**”为设计原则，将岗位职责、固定版本 Skill 工作方法与业务 MCP 工具封装为团队专属的岗位型 AI 数字员工。

## 二、核心底座与生态快照

- **3 个交互式样例沙盒**：客诉并行推进、会后主动跟进、告警自主排障（使用样例数据，未获批准前不动单据、不代发消息）。
- **官方精选 AI 员工模板**：开源自托管仓库默认内置 **7 个基础岗位模板**（经营数据分析师、行情简报员、会议跟进专员、内容运营编辑、客户跟进助理、用户反馈分析师、研发交付助理）；云端 \`kikoteam.com\` 市场持续上新，已扩展至 **11 个官方精选模板**（新增 4 个电商专岗：电商设计师、电商运营工程师、电商增长工程师、电商客服）。
- **12 个官方 Skill 技能包**：\`status-report\`、\`minimax-xlsx\`、\`reconciliation\`、\`synthesize-research\`、\`kb-article\`、\`competitive-brief\`、\`draft-content\`、\`pptx-generator\`、\`code-review\`、\`tavily-search\`、\`market-close\`、\`video-editing\`；支持通过 ZIP、公开 GitHub 仓库、Markdown 文件或在线编辑导入自定义 Skill。
- **官方 MCP 插件生态（12 个）**：免认证（\`A 股行情快查\`、\`Exa 公开资料检索\`）+ 空间/员工连接（\`微信公众号\`、\`飞书云文档\`、\`钉钉待办\`、\`腾讯会议纪要\`、\`GitHub\`、\`纷享销客 CRM\`、\`高德地图\`、\`同花顺 A 股行情\`、\`智谱联网搜索\`、\`Tavily 联网搜索\`），并支持任意自定义远程 HTTPS MCP Server（\`none\` / \`api_key\` / \`bearer\` / \`oauth\`）。
- **三大原生 IM 主动长连接**：飞书（WebSocket 长连接）、钉钉（Stream 长连接）、企业微信（智能机器人长连接）——无需在企业内网暴露公网 Webhook 回调端口即可收发消息。
- **共享模型池与多模态**：支持 \`Chat Completions\`、\`Responses\`、\`Anthropic Messages\` 三类协议；云端支持官方托管模型与平台文生图/文生视频（具体积分规则以平台页面实时显示为准）。
- **企业级治理与安全**：内置「待人工确认」（Human-in-the-loop，任务进入 \`requires_action\` 停稳等待、答复后原位续跑）、版本化能力包分场景授权（私聊 / 群聊 / 触发器）、跨员工事项交接看板（\`WorkItem\`）、跨群历史隔离与显式共享、渠道通讯录与身份核验。
- **部署与技术栈**：Go + Vue 3 + Node.js + PostgreSQL 16+，生产由 \`backend\`、\`event-hub\`、\`agent-engine\` 三镜像组成，支持 \`./start.sh\` 一键本地启动或企业内网容器化多实例部署。

## 三、客观定位与适用边界

| 维度 | 传统 RPA 数字员工 | 个人 AI 助手 / 问答 Bot | 单机开源 Agent 框架 | 单一 IM 原生 AI | KIKO（kikoteam.com） |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 驱动方式 | 固定规则脚本 + UI 点击 | 人类主动提问触发 | 本地/自建服务器运行 | 绑定单一办公软件 | 岗位目标驱动 + 前后台并行推进 |
| 跨 IM 协同 | 弱 | 弱 | 需自研维护连接器 | 局限单一生态 | 飞书/钉钉/企微主动长连接 |
| 人工审批与治理 | 规则级管控 | 弱 | 需自行加固权限隔离 | 跟随 IM 权限 | 内置「待人工确认」与分场景能力包授权 |
| 部署形态 | 商业软件 / 本地客户端 | 云端 SaaS | 自建运维门槛高 | 随 IM 云端/专属版 | 云端 SaaS + 开源自托管双形态 |

**适用边界**：适合希望打通跨 IM 与业务系统、引入岗位化且带审批管控 AI 数字员工的团队；若重度依赖无 API 老旧桌面 C/S 软件的纯图像点击（GUI RPA），建议配合专业 RPA 厂商评估。

---

## 四、官方文档中心摘要（${config.origin}/docs/）

${zhDocs
  .map(
    (d) => `### ${d.title}
- URL: ${d.canonicalUrl}
- Markdown: ${d.mdUrl}
- 更新日期: ${d.updatedAt}
- 结论摘要: ${d.directAnswer}`
  )
  .join('\n\n')}

---

## 五、官方博客与选型文章摘要（${config.origin}/blog/）

${zhPosts
  .map(
    (p) => `### ${p.title}
- URL: ${p.canonicalUrl}
- Markdown: ${p.mdUrl}
- 发布/更新: ${p.publishedAt} / ${p.updatedAt}
- 结论摘要: ${p.directAnswer}`
  )
  .join('\n\n')}

---

## 六、English Documentation & Blog (${config.origin}/en/docs/)

${[...enDocs, ...enPosts]
  .map(
    (item) => `### ${item.title}
- URL: ${item.canonicalUrl}
- Markdown: ${item.mdUrl}
- Updated: ${item.updatedAt}
- Summary: ${item.directAnswer}`
  )
  .join('\n\n')}
`;
}

async function writeFileEnsured(targetPath, content) {
  await fs.mkdir(path.dirname(targetPath), { recursive: true });
  await fs.writeFile(targetPath, content, 'utf8');
}

export async function buildContent({
  webRoot = defaultWebRoot,
  outDir = path.join(defaultWebRoot, 'dist'),
  syncPublic = false,
  writePages = true,
  checkOnly = false,
} = {}) {
  const configPath = path.join(webRoot, 'content', 'site.config.json');
  const config = JSON.parse(await fs.readFile(configPath, 'utf8'));
  const pages = await loadAllContent(webRoot, config);
  const translationMap = buildTranslationMap(pages);
  const allByUrl = new Map(pages.map((p) => [p.urlPath, p]));

  const byLocale = {};
  for (const locale of Object.keys(config.locales)) {
    const l = config.locales[locale];
    byLocale[locale] = {
      docs: sortDocs(
        pages.filter((p) => p.locale === locale && p.section === 'docs'),
        l.docCategories
      ),
      posts: sortPosts(pages.filter((p) => p.locale === locale && p.section === 'blog')),
    };
  }

  const cssRaw = await fs.readFile(path.join(webRoot, 'scripts', 'content-assets', 'site.css'), 'utf8');
  const jsRaw = await fs.readFile(path.join(webRoot, 'scripts', 'content-assets', 'site.js'), 'utf8');
  const assetHash = {
    css: createHash('sha256').update(cssRaw).digest('hex').slice(0, 10),
    js: createHash('sha256').update(jsRaw).digest('hex').slice(0, 10),
  };

  const sitemapXml = generateSitemapXml(config, pages, translationMap);
  const llmsTxt = generateLlmsTxt(config, byLocale.zh.docs, byLocale.zh.posts, byLocale.en.docs, byLocale.en.posts);
  const llmsFullTxt = generateLlmsFullTxt(config, byLocale.zh.docs, byLocale.zh.posts, byLocale.en.docs, byLocale.en.posts);

  const written = [];

  if (!checkOnly && writePages) {
    // Shared static assets.
    await writeFileEnsured(path.join(outDir, 'content-assets', 'site.css'), cssRaw);
    await writeFileEnsured(path.join(outDir, 'content-assets', 'site.js'), jsRaw);
    written.push('content-assets/site.css', 'content-assets/site.js');

    for (const locale of Object.keys(config.locales)) {
      const otherLocale = locale === 'zh' ? 'en' : 'zh';
      const l = config.locales[locale];
      const ui = l.ui;
      const docs = byLocale[locale].docs;
      const posts = byLocale[locale].posts;
      const rssPath = `${l.prefix}/blog/rss.xml`;
      const docCatLabel = new Map(l.docCategories.map((c) => [c.id, c.label]));
      const blogCatLabel = new Map(l.blogCategories.map((c) => [c.id, c.label]));

      // 1. Docs Index page.
      const docsIndexGroups = l.docCategories
        .map((cat) => {
          const items = docs.filter((d) => d.category === cat.id);
          if (items.length === 0) return '';
          return `<section class="k-doc-group" data-k-group>
        <div class="k-doc-group-head">
          <h2>${escapeHtml(cat.label)}</h2>
          <p>${escapeHtml(cat.description)}</p>
        </div>
        <ul class="k-doc-list">
          ${items
            .map((d) => {
              const hay = `${d.title} ${d.description} ${d.tags.join(' ')} ${cat.label}`;
              return `<li data-k-item data-k-category="${escapeHtml(cat.id)}" data-k-haystack="${escapeHtml(hay)}">
            <a href="${escapeHtml(d.urlPath)}">
              <div class="k-doc-link-title">
                <span>${escapeHtml(d.title)}</span>
                <span class="k-arrow" aria-hidden="true">→</span>
              </div>
              <p class="k-doc-link-desc">${escapeHtml(d.description)}</p>
            </a>
          </li>`;
            })
            .join('\n          ')}
        </ul>
      </section>`;
        })
        .filter(Boolean)
        .join('\n      ');

      const docsIndexMain = `<main id="main-content">
  <section class="k-hero">
    <div class="k-container-narrow">
      <div class="k-eyebrow">${escapeHtml(l.docsIndex.eyebrow)}</div>
      <div class="k-hero-row">
        <div>
          <h1>${escapeHtml(l.docsIndex.h1)}</h1>
          <p class="k-hero-lead">${escapeHtml(l.docsIndex.directAnswer)}</p>
        </div>
        <div class="k-hero-actions">
          <span class="k-pill k-pill-emerald">${docs.length} ${escapeHtml(ui.docCountSuffix)}</span>
          <a class="k-pill" href="${escapeHtml(l.docsPath)}index.md">index.md</a>
        </div>
      </div>
      <div class="k-toolbar">
        <div class="k-search-wrap">
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg>
          <input type="search" class="k-search-input" data-k-search placeholder="${escapeHtml(l.docsIndex.searchPlaceholder)}" aria-label="${escapeHtml(l.docsIndex.searchPlaceholder)}" />
        </div>
      </div>
    </div>
  </section>
  <section class="k-section-block">
    <div class="k-container-narrow">
      <div class="k-doc-groups">
        ${docsIndexGroups}
      </div>
      <div class="k-empty" data-k-empty hidden>${escapeHtml(ui.noResults)}</div>
      <aside class="k-ai-strip" aria-label="Machine readable links">
        <div>
          <h3>${escapeHtml(ui.aiIndexTitle)}</h3>
          <p>${escapeHtml(ui.aiIndexDesc)}</p>
        </div>
        <div class="k-ai-links">
          <a href="/llms.txt">/llms.txt</a>
          <a href="/llms-full.txt">/llms-full.txt</a>
          <a href="${escapeHtml(l.docsPath)}index.md">${escapeHtml(l.docsPath)}index.md</a>
          <a href="/sitemap.xml">/sitemap.xml</a>
        </div>
      </aside>
    </div>
  </section>
</main>`;

      const docsIndexSchema = {
        '@context': 'https://schema.org',
        '@graph': [
          ...orgGraphNodes(config, locale),
          {
            '@type': 'CollectionPage',
            name: l.docsIndex.h1,
            description: l.docsIndex.description,
            url: `${config.origin}${l.docsPath}`,
            inLanguage: l.htmlLang,
            isPartOf: { '@id': config.brand.websiteId },
            mainEntity: {
              '@type': 'ItemList',
              itemListElement: docs.map((d, idx) => ({
                '@type': 'ListItem',
                position: idx + 1,
                name: d.title,
                url: d.canonicalUrl,
              })),
            },
          },
          breadcrumbNode([
            { name: ui.navHome, url: `${config.origin}/` },
            { name: ui.navDocs, url: `${config.origin}${l.docsPath}` },
          ]),
        ],
      };

      const docsIndexRel = path.posix.join(l.prefix.replace(/^\//, ''), 'docs', 'index.html');
      await writeFileEnsured(
        path.join(outDir, docsIndexRel),
        renderShell({
          config,
          locale,
          activeSection: 'docs',
          pageTitle: l.docsIndex.title,
          description: l.docsIndex.description,
          keywords: locale === 'zh' ? ['KIKO文档', 'AI员工文档', 'AI数字员工', 'MCP接入', '飞书机器人', '钉钉机器人', '企业微信机器人'] : ['KIKO docs', 'enterprise AI employee', 'AI digital worker', 'MCP', 'open source'],
          canonicalUrl: `${config.origin}${l.docsPath}`,
          mdAlternatePath: `${l.docsPath}index.md`,
          rssPath,
          ogType: 'website',
          alternates: { zh: '/docs/', en: '/en/docs/' },
          switchHref: config.locales[otherLocale].docsPath,
          jsonLd: docsIndexSchema,
          assetHash,
          showDocsMenu: false,
          mainHtml: docsIndexMain,
          localeDocs: docs,
          localePosts: posts,
        })
      );
      await writeFileEnsured(
        path.join(outDir, l.prefix.replace(/^\//, ''), 'docs', 'index.md'),
        renderIndexMarkdownMirror(config, locale, 'docs', docs)
      );
      written.push(docsIndexRel);

      // 2. Individual Docs pages.
      for (let i = 0; i < docs.length; i += 1) {
        const d = docs[i];
        const prev = i > 0 ? docs[i - 1] : null;
        const next = i < docs.length - 1 ? docs[i + 1] : null;
        const pair = d.translationKey ? translationMap.get(`docs:${d.translationKey}`) : null;
        const alternates = pair && pair.zh && pair.en ? { zh: pair.zh.urlPath, en: pair.en.urlPath } : null;
        const switchHref = pair?.[otherLocale]?.urlPath || config.locales[otherLocale].docsPath;

        const sidebarHtml = l.docCategories
          .map((cat) => {
            const items = docs.filter((item) => item.category === cat.id);
            if (items.length === 0) return '';
            return `<div class="k-sidebar-group">
          <div class="k-sidebar-title">${escapeHtml(cat.label)}</div>
          <ul>
            ${items
              .map(
                (item) =>
                  `<li><a href="${escapeHtml(item.urlPath)}"${item.slug === d.slug ? ' aria-current="page"' : ''}>${escapeHtml(item.title)}</a></li>`
              )
              .join('\n            ')}
          </ul>
        </div>`;
          })
          .filter(Boolean)
          .join('\n        ');

        const tocList = renderTocList(d.headings);
        const pagerHtml =
          prev || next
            ? `<nav class="k-pager" aria-label="Pagination">
          ${prev ? `<a href="${escapeHtml(prev.urlPath)}"><span class="k-pager-label">← ${escapeHtml(ui.prevDoc)}</span><span class="k-pager-title">${escapeHtml(prev.title)}</span></a>` : ''}
          ${next ? `<a class="is-next" href="${escapeHtml(next.urlPath)}"><span class="k-pager-label">${escapeHtml(ui.nextDoc)} →</span><span class="k-pager-title">${escapeHtml(next.title)}</span></a>` : ''}
        </nav>`
            : '';

        const fallbackRelated = [...posts.slice(0, 2), ...docs.filter((x) => x.slug !== d.slug).slice(0, 2)];

        const docMain = `<div class="k-docs-layout">
  <aside id="k-docs-sidebar" class="k-sidebar" aria-label="${escapeHtml(ui.docsMenu)}">
    <div class="k-sidebar-close">
      <span>${escapeHtml(ui.docsMenu)}</span>
      <button type="button" data-k-drawer-close>${escapeHtml(ui.closeMenu)}</button>
    </div>
    ${sidebarHtml}
  </aside>
  <main id="main-content">
    <article class="k-paper">
      <nav class="k-breadcrumb" aria-label="Breadcrumb">
        <a href="/">${escapeHtml(ui.navHome)}</a>
        <span class="k-sep" aria-hidden="true">/</span>
        <a href="${escapeHtml(l.docsPath)}">${escapeHtml(ui.navDocs)}</a>
        <span class="k-sep" aria-hidden="true">/</span>
        <span>${escapeHtml(docCatLabel.get(d.category) || d.category)}</span>
      </nav>
      <header class="k-article-header">
        <span class="k-pill k-pill-emerald">${escapeHtml(docCatLabel.get(d.category) || d.category)}</span>
        <h1>${escapeHtml(d.title)}</h1>
        <div class="k-meta-bar">
          <div class="k-meta-row">
            <span>${escapeHtml(ui.updatedAt)}${locale === 'zh' ? '：' : ': '}<time datetime="${escapeHtml(d.updatedAt)}">${escapeHtml(d.updatedAt)}</time></span>
            <span class="k-meta-dot">${d.readingMinutes} ${escapeHtml(ui.readTimeUnit)}</span>
          </div>
          <a class="k-md-link" href="${escapeHtml(d.mdPath)}">${escapeHtml(ui.rawMarkdown)} (.md)</a>
        </div>
      </header>
      <section class="k-direct-answer" aria-label="${escapeHtml(ui.directAnswerLabel)}">
        <div class="k-direct-answer-label">${escapeHtml(ui.directAnswerLabel)}</div>
        <p>${escapeHtml(d.directAnswer)}</p>
      </section>
      ${tocList ? `<details class="k-toc-mobile"><summary>${escapeHtml(ui.tocTitle)}</summary>${tocList}</details>` : ''}
      <div class="k-prose">
        ${d.htmlBody}
      </div>
      ${renderFaqSection(d.faq, ui)}
      <div class="k-entity-note">
        <strong>${escapeHtml(ui.entityNoteTitle)}${locale === 'zh' ? '：' : ': '}</strong>${escapeHtml(l.disambiguation)}
      </div>
      ${renderCtaBox(config, ui)}
      ${pagerHtml}
    </article>
    ${renderRelatedCards(d.related, allByUrl, fallbackRelated, ui)}
  </main>
  <aside class="k-toc" aria-label="${escapeHtml(ui.tocTitle)}">
    ${tocList ? `<div class="k-toc-title">${escapeHtml(ui.tocTitle)}</div>${tocList}` : ''}
  </aside>
</div>`;

        const graph = [
          ...orgGraphNodes(config, locale),
          {
            '@type': 'TechArticle',
            headline: d.title,
            description: d.description,
            url: d.canonicalUrl,
            mainEntityOfPage: d.canonicalUrl,
            datePublished: d.publishedAt,
            dateModified: d.updatedAt,
            inLanguage: l.htmlLang,
            articleSection: docCatLabel.get(d.category) || d.category,
            keywords: d.keywords.length ? d.keywords.join(', ') : d.tags.join(', '),
            wordCount: d.wordCount,
            image: config.ogImage,
            author: { '@id': config.org.id },
            publisher: { '@id': config.org.id },
          },
          breadcrumbNode([
            { name: ui.navHome, url: `${config.origin}/` },
            { name: ui.navDocs, url: `${config.origin}${l.docsPath}` },
            { name: d.title, url: d.canonicalUrl },
          ]),
        ];
        if (d.steps.length > 0) {
          graph.push({
            '@type': 'HowTo',
            name: d.title,
            description: d.description,
            step: d.steps.map((s, idx) => ({
              '@type': 'HowToStep',
              position: idx + 1,
              name: s.name,
              text: s.text,
            })),
          });
        }
        if (d.faq.length > 0) {
          graph.push({
            '@type': 'FAQPage',
            mainEntity: d.faq.map((item) => ({
              '@type': 'Question',
              name: item.q,
              acceptedAnswer: { '@type': 'Answer', text: item.a },
            })),
          });
        }

        const pageTitle = locale === 'zh' ? `${d.seoTitle}｜KIKO 文档` : `${d.seoTitle} | KIKO Docs`;
        const docRel = path.posix.join(l.prefix.replace(/^\//, ''), 'docs', d.slug, 'index.html');
        const mdRel = path.posix.join(l.prefix.replace(/^\//, ''), 'docs', `${d.slug}.md`);

        await writeFileEnsured(
          path.join(outDir, docRel),
          renderShell({
            config,
            locale,
            activeSection: 'docs',
            pageTitle,
            description: d.description,
            keywords: d.keywords.length ? d.keywords : d.tags,
            canonicalUrl: d.canonicalUrl,
            mdAlternatePath: d.mdPath,
            rssPath,
            ogType: 'article',
            publishedAt: d.publishedAt,
            updatedAt: d.updatedAt,
            alternates,
            switchHref,
            jsonLd: { '@context': 'https://schema.org', '@graph': graph },
            assetHash,
            showDocsMenu: true,
            mainHtml: docMain,
            localeDocs: docs,
            localePosts: posts,
          })
        );
        await writeFileEnsured(path.join(outDir, mdRel), renderMarkdownMirror(config, d));
        written.push(docRel);
      }

      // 3. Blog Index page.
      const featured = posts.find((p) => p.featured) || posts[0] || null;
      const restPosts = featured ? posts.filter((p) => p.slug !== featured.slug) : [];
      const activeCats = l.blogCategories.filter((c) => posts.some((p) => p.category === c.id));

      const featuredHtml = featured
        ? `<article class="k-featured-card" data-k-item data-k-category="${escapeHtml(featured.category)}" data-k-haystack="${escapeHtml(`${featured.title} ${featured.description} ${featured.directAnswer} ${featured.tags.join(' ')}`)}">
      <div>
        <div class="k-meta-row">
          <span class="k-pill k-pill-emerald">${escapeHtml(ui.featuredBadge)}</span>
          <span class="k-pill">${escapeHtml(blogCatLabel.get(featured.category) || featured.category)}</span>
          <time datetime="${escapeHtml(featured.publishedAt)}">${escapeHtml(featured.publishedAt)}</time>
          <span class="k-meta-dot">${featured.readingMinutes} ${escapeHtml(ui.readTimeUnit)}</span>
        </div>
        <h2><a href="${escapeHtml(featured.urlPath)}">${escapeHtml(featured.title)}</a></h2>
        <p class="k-post-excerpt">${escapeHtml(featured.description)}</p>
        <div style="margin-top:18px;display:flex;gap:10px;align-items:center;flex-wrap:wrap;">
          <a class="k-btn k-btn-primary" href="${escapeHtml(featured.urlPath)}">${escapeHtml(ui.readMore)}</a>
          <a class="k-md-link" href="${escapeHtml(featured.mdPath)}">.md</a>
        </div>
      </div>
      <div class="k-featured-aside">
        <div>
          <div class="k-featured-aside-label">${escapeHtml(ui.directAnswerLabel)}</div>
          <p style="margin-top:8px;">${escapeHtml(featured.directAnswer)}</p>
        </div>
        <div class="k-meta-row">
          ${featured.tags.slice(0, 3).map((t) => `<span class="k-pill">${escapeHtml(t)}</span>`).join('')}
        </div>
      </div>
    </article>`
        : '';

      const gridHtml = restPosts.length
        ? `<div class="k-post-grid">
      ${restPosts
        .map(
          (p) => `<article class="k-post-card" data-k-item data-k-category="${escapeHtml(p.category)}" data-k-haystack="${escapeHtml(`${p.title} ${p.description} ${p.directAnswer} ${p.tags.join(' ')}`)}">
        <div class="k-meta-row">
          <span class="k-pill k-pill-emerald">${escapeHtml(blogCatLabel.get(p.category) || p.category)}</span>
          <time datetime="${escapeHtml(p.publishedAt)}">${escapeHtml(p.publishedAt)}</time>
          <span class="k-meta-dot">${p.readingMinutes} ${escapeHtml(ui.readTimeUnit)}</span>
        </div>
        <h3><a href="${escapeHtml(p.urlPath)}">${escapeHtml(p.title)}</a></h3>
        <p class="k-post-excerpt">${escapeHtml(p.description)}</p>
        <div class="k-card-footer">
          <a href="${escapeHtml(p.urlPath)}">${escapeHtml(ui.readMore)} →</a>
          <a class="k-md-link" href="${escapeHtml(p.mdPath)}">.md</a>
        </div>
      </article>`
        )
        .join('\n      ')}
    </div>`
        : '';

      const chipsHtml =
        activeCats.length > 1
          ? `<div class="k-chips" role="group" aria-label="Category filter">
        <button type="button" class="k-chip is-active" data-k-filter-chip="all" aria-pressed="true">${escapeHtml(ui.allCategories)}</button>
        ${activeCats
          .map(
            (c) =>
              `<button type="button" class="k-chip" data-k-filter-chip="${escapeHtml(c.id)}" aria-pressed="false">${escapeHtml(c.label)}</button>`
          )
          .join('\n        ')}
      </div>`
          : '';

      const blogIndexMain = `<main id="main-content">
  <section class="k-hero">
    <div class="k-container-narrow">
      <div class="k-eyebrow">${escapeHtml(l.blogIndex.eyebrow)}</div>
      <div class="k-hero-row">
        <div>
          <h1>${escapeHtml(l.blogIndex.h1)}</h1>
          <p class="k-hero-lead">${escapeHtml(l.blogIndex.directAnswer)}</p>
        </div>
        <div class="k-hero-actions">
          <span class="k-pill k-pill-emerald">${posts.length} ${escapeHtml(ui.postCountSuffix)}</span>
          <a class="k-pill" href="${escapeHtml(rssPath)}">${escapeHtml(ui.rssLabel)}</a>
          <a class="k-pill" href="${escapeHtml(l.blogPath)}index.md">index.md</a>
        </div>
      </div>
      <div class="k-toolbar">
        <div class="k-search-wrap">
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg>
          <input type="search" class="k-search-input" data-k-search placeholder="${escapeHtml(l.blogIndex.searchPlaceholder)}" aria-label="${escapeHtml(l.blogIndex.searchPlaceholder)}" />
        </div>
        ${chipsHtml}
      </div>
    </div>
  </section>
  <section class="k-section-block">
    <div class="k-container-narrow">
      ${featuredHtml}
      ${gridHtml}
      <div class="k-empty" data-k-empty hidden>${escapeHtml(ui.noResults)}</div>
      <aside class="k-ai-strip" aria-label="Machine readable links">
        <div>
          <h3>${escapeHtml(ui.aiIndexTitle)}</h3>
          <p>${escapeHtml(ui.aiIndexDesc)}</p>
        </div>
        <div class="k-ai-links">
          <a href="${escapeHtml(rssPath)}">${escapeHtml(rssPath)}</a>
          <a href="${escapeHtml(l.blogPath)}index.md">${escapeHtml(l.blogPath)}index.md</a>
          <a href="/llms.txt">/llms.txt</a>
          <a href="/llms-full.txt">/llms-full.txt</a>
        </div>
      </aside>
    </div>
  </section>
</main>`;

      const blogIndexSchema = {
        '@context': 'https://schema.org',
        '@graph': [
          ...orgGraphNodes(config, locale),
          {
            '@type': 'CollectionPage',
            name: l.blogIndex.h1,
            description: l.blogIndex.description,
            url: `${config.origin}${l.blogPath}`,
            inLanguage: l.htmlLang,
            isPartOf: { '@id': config.brand.websiteId },
            mainEntity: {
              '@type': 'ItemList',
              itemListElement: posts.map((p, idx) => ({
                '@type': 'ListItem',
                position: idx + 1,
                name: p.title,
                url: p.canonicalUrl,
              })),
            },
          },
          breadcrumbNode([
            { name: ui.navHome, url: `${config.origin}/` },
            { name: ui.navBlog, url: `${config.origin}${l.blogPath}` },
          ]),
        ],
      };

      const blogIndexRel = path.posix.join(l.prefix.replace(/^\//, ''), 'blog', 'index.html');
      await writeFileEnsured(
        path.join(outDir, blogIndexRel),
        renderShell({
          config,
          locale,
          activeSection: 'blog',
          pageTitle: l.blogIndex.title,
          description: l.blogIndex.description,
          keywords: locale === 'zh' ? ['AI员工', '数字员工', 'AI数字员工', '选型指南', 'OpenClaw对比', 'KIKO博客'] : ['enterprise AI employee', 'AI digital worker', 'MCP platform', 'KIKO blog'],
          canonicalUrl: `${config.origin}${l.blogPath}`,
          mdAlternatePath: `${l.blogPath}index.md`,
          rssPath,
          ogType: 'website',
          alternates: { zh: '/blog/', en: '/en/blog/' },
          switchHref: config.locales[otherLocale].blogPath,
          jsonLd: blogIndexSchema,
          assetHash,
          showDocsMenu: false,
          mainHtml: blogIndexMain,
          localeDocs: docs,
          localePosts: posts,
        })
      );
      await writeFileEnsured(
        path.join(outDir, l.prefix.replace(/^\//, ''), 'blog', 'index.md'),
        renderIndexMarkdownMirror(config, locale, 'blog', posts)
      );
      await writeFileEnsured(
        path.join(outDir, l.prefix.replace(/^\//, ''), 'blog', 'rss.xml'),
        generateRssXml(config, locale, posts)
      );
      written.push(blogIndexRel);

      // 4. Individual Blog Post pages.
      for (const p of posts) {
        const pair = p.translationKey ? translationMap.get(`blog:${p.translationKey}`) : null;
        const alternates = pair && pair.zh && pair.en ? { zh: pair.zh.urlPath, en: pair.en.urlPath } : null;
        const switchHref = pair?.[otherLocale]?.urlPath || config.locales[otherLocale].blogPath;
        const tocList = renderTocList(p.headings);
        const fallbackRelated = [...posts.filter((x) => x.slug !== p.slug).slice(0, 2), ...docs.slice(0, 2)];

        const postMain = `<div class="k-article-layout">
  <main id="main-content">
    <article class="k-paper">
      <nav class="k-breadcrumb" aria-label="Breadcrumb">
        <a href="/">${escapeHtml(ui.navHome)}</a>
        <span class="k-sep" aria-hidden="true">/</span>
        <a href="${escapeHtml(l.blogPath)}">${escapeHtml(ui.navBlog)}</a>
        <span class="k-sep" aria-hidden="true">/</span>
        <span>${escapeHtml(blogCatLabel.get(p.category) || p.category)}</span>
      </nav>
      <header class="k-article-header">
        <div class="k-meta-row">
          <span class="k-pill k-pill-emerald">${escapeHtml(blogCatLabel.get(p.category) || p.category)}</span>
          ${p.tags.filter((t) => t !== (blogCatLabel.get(p.category) || p.category)).slice(0, 4).map((t) => `<span class="k-pill">${escapeHtml(t)}</span>`).join('')}
        </div>
        <h1>${escapeHtml(p.title)}</h1>
        <div class="k-meta-bar">
          <div class="k-meta-row">
            <span>${escapeHtml(p.author)}</span>
            <span class="k-meta-dot">${escapeHtml(ui.publishedAt)} <time datetime="${escapeHtml(p.publishedAt)}">${escapeHtml(p.publishedAt)}</time></span>
            ${p.updatedAt !== p.publishedAt ? `<span class="k-meta-dot">${escapeHtml(ui.updatedAt)} <time datetime="${escapeHtml(p.updatedAt)}">${escapeHtml(p.updatedAt)}</time></span>` : ''}
            <span class="k-meta-dot">${p.readingMinutes} ${escapeHtml(ui.readTimeUnit)}</span>
          </div>
          <a class="k-md-link" href="${escapeHtml(p.mdPath)}">${escapeHtml(ui.rawMarkdown)} (.md)</a>
        </div>
      </header>
      <section class="k-direct-answer" aria-label="${escapeHtml(ui.directAnswerLabel)}">
        <div class="k-direct-answer-label">${escapeHtml(ui.directAnswerLabel)}</div>
        <p>${escapeHtml(p.directAnswer)}</p>
      </section>
      ${tocList ? `<details class="k-toc-mobile"><summary>${escapeHtml(ui.tocTitle)}</summary>${tocList}</details>` : ''}
      <div class="k-prose">
        ${p.htmlBody}
      </div>
      ${renderFaqSection(p.faq, ui)}
      <div class="k-entity-note">
        <strong>${escapeHtml(ui.entityNoteTitle)}${locale === 'zh' ? '：' : ': '}</strong>${escapeHtml(l.disambiguation)}
      </div>
      ${renderCtaBox(config, ui)}
    </article>
    ${renderRelatedCards(p.related, allByUrl, fallbackRelated, ui)}
  </main>
  <aside class="k-toc" aria-label="${escapeHtml(ui.tocTitle)}">
    ${tocList ? `<div class="k-toc-title">${escapeHtml(ui.tocTitle)}</div>${tocList}` : ''}
  </aside>
</div>`;

        const graph = [
          ...orgGraphNodes(config, locale),
          {
            '@type': 'BlogPosting',
            headline: p.title,
            description: p.description,
            url: p.canonicalUrl,
            mainEntityOfPage: p.canonicalUrl,
            datePublished: p.publishedAt,
            dateModified: p.updatedAt,
            inLanguage: l.htmlLang,
            articleSection: blogCatLabel.get(p.category) || p.category,
            keywords: p.keywords.length ? p.keywords.join(', ') : p.tags.join(', '),
            wordCount: p.wordCount,
            image: config.ogImage,
            author: {
              '@type': 'Organization',
              '@id': config.org.id,
              name: p.author,
            },
            publisher: { '@id': config.org.id },
          },
          breadcrumbNode([
            { name: ui.navHome, url: `${config.origin}/` },
            { name: ui.navBlog, url: `${config.origin}${l.blogPath}` },
            { name: p.title, url: p.canonicalUrl },
          ]),
        ];
        if (p.faq.length > 0) {
          graph.push({
            '@type': 'FAQPage',
            mainEntity: p.faq.map((item) => ({
              '@type': 'Question',
              name: item.q,
              acceptedAnswer: { '@type': 'Answer', text: item.a },
            })),
          });
        }

        const pageTitle = locale === 'zh' ? `${p.seoTitle}｜KIKO 博客` : `${p.seoTitle} | KIKO Blog`;
        const postRel = path.posix.join(l.prefix.replace(/^\//, ''), 'blog', p.slug, 'index.html');
        const mdRel = path.posix.join(l.prefix.replace(/^\//, ''), 'blog', `${p.slug}.md`);

        await writeFileEnsured(
          path.join(outDir, postRel),
          renderShell({
            config,
            locale,
            activeSection: 'blog',
            pageTitle,
            description: p.description,
            keywords: p.keywords.length ? p.keywords : p.tags,
            canonicalUrl: p.canonicalUrl,
            mdAlternatePath: p.mdPath,
            rssPath,
            ogType: 'article',
            publishedAt: p.publishedAt,
            updatedAt: p.updatedAt,
            alternates,
            switchHref,
            jsonLd: { '@context': 'https://schema.org', '@graph': graph },
            assetHash,
            showDocsMenu: false,
            mainHtml: postMain,
            localeDocs: docs,
            localePosts: posts,
          })
        );
        await writeFileEnsured(path.join(outDir, mdRel), renderMarkdownMirror(config, p));
        written.push(postRel);
      }
    }

    // Root machine-readable SEO/GEO indexes.
    await writeFileEnsured(path.join(outDir, 'sitemap.xml'), sitemapXml);
    await writeFileEnsured(path.join(outDir, 'llms.txt'), llmsTxt);
    await writeFileEnsured(path.join(outDir, 'llms-full.txt'), llmsFullTxt);
    written.push('sitemap.xml', 'llms.txt', 'llms-full.txt');
  }

  if (!checkOnly && syncPublic) {
    const publicDir = path.join(webRoot, 'public');
    await writeFileEnsured(path.join(publicDir, 'sitemap.xml'), sitemapXml);
    await writeFileEnsured(path.join(publicDir, 'llms.txt'), llmsTxt);
    await writeFileEnsured(path.join(publicDir, 'llms-full.txt'), llmsFullTxt);
  }

  return {
    pagesCount: pages.length,
    counts: {
      zhDocs: byLocale.zh.docs.length,
      zhPosts: byLocale.zh.posts.length,
      enDocs: byLocale.en.docs.length,
      enPosts: byLocale.en.posts.length,
    },
    writtenCount: written.length,
  };
}

function parseArgs(argv) {
  const opts = {
    outDir: path.join(defaultWebRoot, 'dist'),
    syncPublic: false,
    writePages: true,
    checkOnly: false,
  };
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === '--out' && argv[i + 1]) {
      opts.outDir = path.resolve(process.cwd(), argv[i + 1]);
      i += 1;
    } else if (arg === '--sync-public') {
      opts.syncPublic = true;
    } else if (arg === '--no-pages') {
      opts.writePages = false;
    } else if (arg === '--check') {
      opts.checkOnly = true;
    } else if (arg === '--help' || arg === '-h') {
      console.log('Usage: node scripts/build-content.mjs [--out <dir>] [--sync-public] [--no-pages] [--check]');
      process.exit(0);
    }
  }
  return opts;
}

if (process.argv[1] && path.resolve(process.argv[1]) === __filename) {
  const opts = parseArgs(process.argv.slice(2));
  const result = await buildContent(opts);
  const mode = opts.checkOnly ? 'validated' : 'built';
  console.log(
    `[kiko-ssg] ${mode} ${result.pagesCount} articles (zh: ${result.counts.zhDocs} docs / ${result.counts.zhPosts} blog, en: ${result.counts.enDocs} docs / ${result.counts.enPosts} blog)` +
      (opts.checkOnly ? '' : ` -> ${opts.outDir}${opts.syncPublic ? ' + public/' : ''}`)
  );
}
