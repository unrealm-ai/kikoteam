#!/usr/bin/env node
// Zero-extra-dependency static site generator for KIKO /docs, /blog, /en/docs, and /en/blog.
// Reuses markdown-it already declared in web/package.json; emits full HTML, .md mirrors,
// sitemap.xml (with hreflang), rss.xml, llms.txt, llms-full.txt, and optimized editorial media.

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
  const md = new MarkdownIt({ html: false, linkify: true, typographer: false });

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
    return (
      `<div class="k-code-block">` +
      `<div class="k-code-bar"><span>${escapeHtml(langLabel)}</span>` +
      `<button type="button" class="k-copy-btn" data-k-copy data-k-copied="${escapeHtml(ui.copiedCode)}">${escapeHtml(ui.copyCode)}</button></div>` +
      `<pre><code class="language-${escapeHtml(info)}">${escapeHtml(token.content)}</code></pre>` +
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
          const anchor = new state.Token('html_inline', '', 0);
          anchor.content = ` <a class="k-heading-anchor" href="#${escapeHtml(id)}" aria-label="${escapeHtml(text)}">#</a>`;
          inline.children.push(anchor);
        }
      }

      if (t.type === 'blockquote_open') {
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

/* ── Bespoke Crisp Inline Vector Icons & Architectural Diagrams ──── */
function renderQuickIcon(name) {
  switch (name) {
    case 'rocket':
      return `<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/></svg>`;
    case 'channels':
      return `<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="6" cy="6" r="2.5"/><circle cx="18" cy="6" r="2.5"/><circle cx="12" cy="18" r="2.5"/><path d="M8 7.5 11 15.5M16 7.5 13 15.5M8.5 6h7"/></svg>`;
    default:
      return `<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m12 3 9 4.5-9 4.5-9-4.5Z"/><path d="m3 12 9 4.5 9-4.5"/><path d="m3 16.5 9 4.5 9-4.5"/></svg>`;
  }
}

function renderDocsTopologySvg(locale) {
  const zh = locale === 'zh';
  return `<svg viewBox="0 0 880 184" fill="none" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="${zh ? 'KIKO 三容器协同拓扑示意图' : 'KIKO three-container architecture diagram'}">
  <defs>
    <marker id="k-arr" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
      <path d="M1 1.5L8.5 5L1 8.5" stroke="#047857" stroke-width="1.5" fill="none" stroke-linecap="round" stroke-linejoin="round"/>
    </marker>
    <marker id="k-arr-ink" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
      <path d="M1 1.5L8.5 5L1 8.5" stroke="#525D58" stroke-width="1.5" fill="none" stroke-linecap="round" stroke-linejoin="round"/>
    </marker>
  </defs>
  <!-- Left: Channels -->
  <rect x="4" y="16" width="168" height="38" rx="4" fill="#FFFFFF" stroke="#D3DBD7"/>
  <text x="20" y="39" fill="#0A0D0C" font-size="13" font-weight="600" font-family="Inter, PingFang SC, sans-serif">${zh ? '飞书 · WebSocket' : 'Feishu · WebSocket'}</text>
  <rect x="4" y="72" width="168" height="38" rx="4" fill="#FFFFFF" stroke="#D3DBD7"/>
  <text x="20" y="95" fill="#0A0D0C" font-size="13" font-weight="600" font-family="Inter, PingFang SC, sans-serif">${zh ? '钉钉 · Stream' : 'DingTalk · Stream'}</text>
  <rect x="4" y="128" width="168" height="38" rx="4" fill="#FFFFFF" stroke="#D3DBD7"/>
  <text x="20" y="151" fill="#0A0D0C" font-size="13" font-weight="600" font-family="Inter, PingFang SC, sans-serif">${zh ? '企业微信 · 长连接' : 'WeCom · Bot link'}</text>

  <!-- Connectors to event-hub -->
  <path d="M172 35H204V91H230" stroke="#047857" stroke-width="1.5" marker-end="url(#k-arr)"/>
  <path d="M172 91H230" stroke="#047857" stroke-width="1.5"/>
  <path d="M172 147H204V91" stroke="#047857" stroke-width="1.5"/>

  <!-- event-hub -->
  <rect x="234" y="36" width="164" height="110" rx="5" fill="#FFFFFF" stroke="#0A0D0C" stroke-width="1.25"/>
  <rect x="234" y="36" width="164" height="4" rx="2" fill="#1EC28B"/>
  <text x="252" y="70" fill="#0A0D0C" font-size="14" font-weight="700" font-family="JetBrains Mono, ui-monospace, monospace">event-hub</text>
  <text x="252" y="94" fill="#525D58" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '主动向外长连接' : 'Outbound IM links'}</text>
  <text x="252" y="114" fill="#525D58" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? 'Cron 单活调度' : 'Single-active Cron'}</text>
  <text x="252" y="134" fill="#525D58" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? 'SQL 自动迁移' : 'Auto SQL migrations'}</text>

  <!-- Connector hub -> backend -->
  <path d="M398 91H438" stroke="#047857" stroke-width="1.5" marker-end="url(#k-arr)"/>

  <!-- backend -->
  <rect x="442" y="24" width="196" height="134" rx="5" fill="#0B0F0E"/>
  <text x="460" y="58" fill="#FFFFFF" font-size="14" font-weight="700" font-family="JetBrains Mono, ui-monospace, monospace">backend</text>
  <text x="460" y="80" fill="#1EC28B" font-size="12.5" font-weight="600" font-family="Inter, PingFang SC, sans-serif">${zh ? '唯一公网入口 · SSE' : 'Single public entry'}</text>
  <line x1="460" y1="94" x2="620" y2="94" stroke="#252D2A"/>
  <text x="460" y="116" fill="#D5DDD9" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? 'RBAC · 能力包鉴权' : 'RBAC &amp; package auth'}</text>
  <text x="460" y="136" fill="#D5DDD9" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '待人工确认状态机' : 'HITL approval gate'}</text>

  <!-- Connector backend -> agent-engine -->
  <path d="M638 91H678" stroke="#525D58" stroke-width="1.5" marker-end="url(#k-arr-ink)"/>

  <!-- agent-engine -->
  <rect x="682" y="24" width="194" height="134" rx="5" fill="#FFFFFF" stroke="#0A0D0C" stroke-width="1.25"/>
  <text x="700" y="58" fill="#0A0D0C" font-size="14" font-weight="700" font-family="JetBrains Mono, ui-monospace, monospace">agent-engine</text>
  <text x="700" y="80" fill="#047857" font-size="12.5" font-weight="600" font-family="Inter, PingFang SC, sans-serif">${zh ? '可多实例水平扩展' : 'Horizontally scalable'}</text>
  <line x1="700" y1="94" x2="858" y2="94" stroke="#E2E6E4"/>
  <text x="700" y="116" fill="#525D58" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '前后台并行 Session' : 'Parallel task sessions'}</text>
  <text x="700" y="136" fill="#525D58" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '固定版本 Skill + MCP' : 'Pinned Skills &amp; MCP'}</text>
</svg>`;
}

function renderBlogDiagram(kind, locale = 'zh') {
  const zh = locale === 'zh';
  switch (kind) {
    case 'compare-quadrant':
      return `<div class="k-post-diagram"><svg viewBox="0 0 880 220" fill="none" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="${zh ? '四类产品抽象层级对照图' : 'Abstraction level comparison across four AI platform types'}">
  <line x1="60" y1="184" x2="840" y2="184" stroke="#0A0D0C" stroke-width="1.2"/>
  <line x1="60" y1="24" x2="60" y2="184" stroke="#0A0D0C" stroke-width="1.2"/>
  <text x="450" y="208" text-anchor="middle" fill="#525D58" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '组织协同与跨 IM 深度 →' : 'Cross-IM team collaboration depth →'}</text>
  <text x="24" y="108" fill="#525D58" font-size="12.5" transform="rotate(-90 24 108)" text-anchor="middle" font-family="Inter, PingFang SC, sans-serif">${zh ? '任务自主闭环 →' : 'Autonomous task closure →'}</text>
  <line x1="450" y1="24" x2="450" y2="184" stroke="#D3DBD7" stroke-dasharray="4 4"/>
  <line x1="60" y1="104" x2="840" y2="104" stroke="#D3DBD7" stroke-dasharray="4 4"/>
  <rect x="120" y="122" width="160" height="44" rx="4" fill="#FFFFFF" stroke="#D3DBD7"/>
  <text x="200" y="149" text-anchor="middle" fill="#0A0D0C" font-size="13.5" font-weight="600" font-family="Inter, PingFang SC, sans-serif">${zh ? 'Coze · 轻量 Bot' : 'Coze · Light bots'}</text>
  <rect x="190" y="48" width="176" height="44" rx="4" fill="#FFFFFF" stroke="#D3DBD7"/>
  <text x="278" y="75" text-anchor="middle" fill="#0A0D0C" font-size="13.5" font-weight="600" font-family="Inter, PingFang SC, sans-serif">${zh ? 'Dify · 工作流 / RAG' : 'Dify · Workflows / RAG'}</text>
  <rect x="490" y="114" width="180" height="44" rx="4" fill="#FFFFFF" stroke="#D3DBD7"/>
  <text x="580" y="141" text-anchor="middle" fill="#0A0D0C" font-size="13.5" font-weight="600" font-family="Inter, PingFang SC, sans-serif">${zh ? 'BetterYeah · 商业套件' : 'BetterYeah · Suite'}</text>
  <rect x="610" y="40" width="218" height="50" rx="4" fill="#0B0F0E"/>
  <rect x="610" y="40" width="5" height="50" fill="#1EC28B"/>
  <text x="722" y="69" text-anchor="middle" fill="#FFFFFF" font-size="13.5" font-weight="700" font-family="Inter, PingFang SC, sans-serif">${zh ? 'KIKO · 岗位型 AI 员工' : 'KIKO · Role AI Employees'}</text>
</svg></div>`;
    case 'cross-im':
      return `<div class="k-post-diagram"><svg viewBox="0 0 880 190" fill="none" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="${zh ? '企微、飞书、钉钉单向跨群协同示意图' : 'One-way cross-group collaboration across WeCom, Feishu, and DingTalk'}">
  <rect x="20" y="34" width="186" height="122" rx="4" fill="#FFFFFF" stroke="#D3DBD7"/>
  <text x="40" y="68" fill="#047857" font-size="12.5" font-weight="600" font-family="Inter, PingFang SC, sans-serif">${zh ? '对外触客' : 'Customer-facing'}</text>
  <text x="40" y="94" fill="#0A0D0C" font-size="15" font-weight="700" font-family="Inter, PingFang SC, sans-serif">${zh ? '企业微信客户群' : 'WeCom client chat'}</text>
  <text x="40" y="120" fill="#525D58" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '验证码核验联系人' : 'Verified contact mapping'}</text>
  <text x="40" y="140" fill="#525D58" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '仅草稿，不越权外发' : 'Draft only · no auto-send'}</text>
  <path d="M206 95H286" stroke="#047857" stroke-width="1.6"/>
  <text x="246" y="84" text-anchor="middle" fill="#047857" font-size="12" font-family="Inter, PingFang SC, sans-serif">${zh ? '单向读取' : 'Read-only'}</text>
  <rect x="286" y="24" width="308" height="142" rx="5" fill="#0B0F0E"/>
  <rect x="286" y="24" width="308" height="4" fill="#1EC28B"/>
  <text x="312" y="62" fill="#FFFFFF" font-size="15" font-weight="700" font-family="Inter, PingFang SC, sans-serif">${zh ? 'KIKO 跨平台 AI 员工' : 'KIKO Cross-IM AI Employee'}</text>
  <text x="312" y="90" fill="#D5DDD9" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '1. 提炼现象与复现线索' : '1. Extract symptoms &amp; repro clues'}</text>
  <text x="312" y="114" fill="#D5DDD9" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '2. 检索 GitHub PR / 飞书云文档 / CRM' : '2. Query GitHub PRs / Feishu Docs / CRM'}</text>
  <text x="312" y="138" fill="#1EC28B" font-size="12.5" font-weight="600" font-family="Inter, PingFang SC, sans-serif">${zh ? '3. 待人工确认后输出对外答复' : '3. Draft reply after human approval'}</text>
  <path d="M594 64H674" stroke="#525D58" stroke-width="1.5"/>
  <path d="M594 126H674" stroke="#525D58" stroke-width="1.5"/>
  <rect x="674" y="34" width="186" height="54" rx="4" fill="#FFFFFF" stroke="#D3DBD7"/>
  <text x="694" y="66" fill="#0A0D0C" font-size="14" font-weight="650" font-family="Inter, PingFang SC, sans-serif">${zh ? '飞书 · 产研与文档' : 'Feishu · R&amp;D &amp; Docs'}</text>
  <rect x="674" y="102" width="186" height="54" rx="4" fill="#FFFFFF" stroke="#D3DBD7"/>
  <text x="694" y="134" fill="#0A0D0C" font-size="14" font-weight="650" font-family="Inter, PingFang SC, sans-serif">${zh ? '钉钉 · 审批与待办' : 'DingTalk · To-Dos'}</text>
</svg></div>`;
    case 'hitl-flow':
      return `<div class="k-post-diagram"><svg viewBox="0 0 880 156" fill="none" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="${zh ? '待人工确认 requires_action 状态机流程' : 'Human-in-the-loop requires_action state machine flow'}">
  <rect x="16" y="42" width="172" height="72" rx="4" fill="#FFFFFF" stroke="#D3DBD7"/>
  <text x="36" y="72" fill="#0A0D0C" font-size="13.5" font-weight="700" font-family="Inter, PingFang SC, sans-serif">${zh ? '后台任务运行' : 'Background task'}</text>
  <text x="36" y="94" fill="#525D58" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '只读分析与起草' : 'Read-only check &amp; draft'}</text>
  <path d="M188 78H236" stroke="#0A0D0C" stroke-width="1.4"/>
  <rect x="236" y="32" width="196" height="92" rx="5" fill="#0B0F0E"/>
  <rect x="236" y="32" width="196" height="4" fill="#1EC28B"/>
  <text x="256" y="66" fill="#1EC28B" font-size="12.5" font-weight="600" font-family="JetBrains Mono, ui-monospace, monospace">requires_action</text>
  <text x="256" y="88" fill="#FFFFFF" font-size="13.5" font-weight="650" font-family="Inter, PingFang SC, sans-serif">${zh ? '命中高风险 · 停稳挂起' : 'High risk · cleanly paused'}</text>
  <text x="256" y="108" fill="#A6B2AD" font-size="12" font-family="Inter, PingFang SC, sans-serif">${zh ? '持久化状态与 Diff' : 'State &amp; diff persisted'}</text>
  <path d="M432 78H480" stroke="#047857" stroke-width="1.6"/>
  <rect x="480" y="42" width="176" height="72" rx="4" fill="#EEF8F4" stroke="#047857"/>
  <text x="500" y="72" fill="#047857" font-size="13.5" font-weight="700" font-family="Inter, PingFang SC, sans-serif">${zh ? '指定确认人审批' : 'Designated approver'}</text>
  <text x="500" y="94" fill="#242B28" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '单次生效 · 不可撤回' : 'Single-use · auditable'}</text>
  <path d="M656 78H704" stroke="#047857" stroke-width="1.6"/>
  <rect x="704" y="42" width="160" height="72" rx="4" fill="#FFFFFF" stroke="#0A0D0C" stroke-width="1.2"/>
  <text x="724" y="72" fill="#0A0D0C" font-size="13.5" font-weight="700" font-family="Inter, PingFang SC, sans-serif">${zh ? '原位续跑' : 'Resume in place'}</text>
  <text x="724" y="94" fill="#525D58" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '复用原 Task Session' : 'Same Task Session'}</text>
</svg></div>`;
    case 'parallel-lanes':
      return `<div class="k-post-diagram"><svg viewBox="0 0 880 184" fill="none" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="${zh ? '前台对话与三条后台任务并行泳道图' : 'Foreground chat with three parallel background task lanes'}">
  <rect x="16" y="20" width="848" height="36" rx="4" fill="#0B0F0E"/>
  <text x="36" y="43" fill="#FFFFFF" font-size="13" font-weight="650" font-family="Inter, PingFang SC, sans-serif">${zh ? '主对话 (Conversation) · 前台持续沟通不阻塞' : 'Main Conversation · non-blocking foreground chat'}</text>
  <circle cx="838" cy="38" r="5" fill="#1EC28B"/>
  <rect x="16" y="70" width="272" height="92" rx="4" fill="#FFFFFF" stroke="#D3DBD7"/>
  <text x="34" y="98" fill="#047857" font-size="12" font-weight="600" font-family="JetBrains Mono, ui-monospace, monospace">Task A</text>
  <text x="34" y="122" fill="#0A0D0C" font-size="14" font-weight="700" font-family="Inter, PingFang SC, sans-serif">${zh ? '客诉并行核查' : 'Parallel claim triage'}</text>
  <text x="34" y="144" fill="#525D58" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '分诊表 · 回复草稿 · 待确认赔付' : 'Case log · drafts · approval gate'}</text>
  <rect x="304" y="70" width="272" height="92" rx="4" fill="#FFFFFF" stroke="#D3DBD7"/>
  <text x="322" y="98" fill="#047857" font-size="12" font-weight="600" font-family="JetBrains Mono, ui-monospace, monospace">Task B</text>
  <text x="322" y="122" fill="#0A0D0C" font-size="14" font-weight="700" font-family="Inter, PingFang SC, sans-serif">${zh ? '会后待办主动跟进' : 'Post-meeting follow-up'}</text>
  <text x="322" y="144" fill="#525D58" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '决议表 · 行动项 · 原文出处' : 'Decisions · owners · citations'}</text>
  <rect x="592" y="70" width="272" height="92" rx="4" fill="#FFFFFF" stroke="#D3DBD7"/>
  <text x="610" y="98" fill="#047857" font-size="12" font-weight="600" font-family="JetBrains Mono, ui-monospace, monospace">Task C</text>
  <text x="610" y="122" fill="#0A0D0C" font-size="14" font-weight="700" font-family="Inter, PingFang SC, sans-serif">${zh ? '电商 Excel 回款对账' : 'Excel settlement check'}</text>
  <text x="610" y="144" fill="#525D58" font-size="12.5" font-family="Inter, PingFang SC, sans-serif">${zh ? '沙箱脚本校验 · 差异明细表' : 'Sandbox script · variance sheet'}</text>
</svg></div>`;
    default:
      return '';
  }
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

async function loadTemplatesCatalog(webRoot) {
  const catalogPath = path.join(webRoot, 'content', 'templates.json');
  try {
    const raw = await fs.readFile(catalogPath, 'utf8');
    const parsed = JSON.parse(raw);
    const templates = Array.isArray(parsed.templates) ? parsed.templates : [];
    for (const tpl of templates) {
      if (!SLUG_RE.test(String(tpl.key || ''))) {
        throw new Error(`content/templates.json: invalid template key "${tpl.key}"`);
      }
      if (!tpl.zh?.name || !tpl.en?.name) {
        throw new Error(`content/templates.json: template "${tpl.key}" must contain zh and en copy`);
      }
    }
    return {
      revision: parsed.revision ?? 0,
      templates: [...templates].sort((a, b) => (b.rank ?? 0) - (a.rank ?? 0) || a.key.localeCompare(b.key, 'en')),
      skills: parsed.skills && typeof parsed.skills === 'object' ? parsed.skills : {},
      plugins: parsed.plugins && typeof parsed.plugins === 'object' ? parsed.plugins : {},
    };
  } catch (err) {
    if (err && err.code === 'ENOENT') {
      return { revision: 0, templates: [], skills: {}, plugins: {} };
    }
    throw err;
  }
}

async function loadOptionalFile(filePath) {
  try {
    return await fs.readFile(filePath, 'utf8');
  } catch (err) {
    if (err && err.code === 'ENOENT') return null;
    throw err;
  }
}

async function loadAllContent(webRoot, config, templateCatalog = { templates: [] }) {
  const contentRoot = path.join(webRoot, 'content');
  const pages = [];
  const errors = [];
  const seenUrls = new Set();
  const seenTranslation = new Set();

  for (const locale of Object.keys(config.locales)) {
    const localeCfg = config.locales[locale];
    const renderer = createMarkdownRenderer(config.origin, localeCfg.ui);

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

        const combinedText = `${data.title || ''}\n${data.description || ''}\n${data.directAnswer || ''}\n${body}`;
        if (/\bKIKO\b/.test(combinedText) && !/kikoteam/i.test(combinedText)) {
          errors.push(`${relPath}: mentions KIKO without disambiguating with Kikoteam / kikoteam.com`);
        }

        const urlPath = `${localeCfg.prefix}/${section}/${slug}/`;
        const mdPath = `${localeCfg.prefix}/${section}/${slug}.md`;
        if (seenUrls.has(urlPath)) errors.push(`${relPath}: duplicate URL path ${urlPath}`);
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
        const htmlBody = renderer.render(body, env);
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
          cover: data.cover ? String(data.cover).trim() : '',
          coverAlt: data.coverAlt ? String(data.coverAlt).trim() : '',
          diagram: data.diagram ? String(data.diagram).trim() : '',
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

  const validTargets = new Set([
    '/', '/en/', '/login', '/register',
    '/angel/', '/en/angel/',
    '/docs/', '/blog/', '/templates/',
    '/en/docs/', '/en/blog/', '/en/templates/',
    '/docs/index.md', '/blog/index.md', '/templates/index.md',
    '/en/docs/index.md', '/en/blog/index.md', '/en/templates/index.md',
    '/blog/rss.xml', '/en/blog/rss.xml',
    '/llms.txt', '/llms-full.txt', '/sitemap.xml', '/robots.txt',
  ]);
  for (const tpl of templateCatalog.templates || []) {
    validTargets.add(`/templates/${tpl.key}/`);
    validTargets.add(`/templates/${tpl.key}.md`);
    validTargets.add(`/en/templates/${tpl.key}/`);
    validTargets.add(`/en/templates/${tpl.key}.md`);
  }
  for (const p of pages) {
    validTargets.add(p.urlPath);
    validTargets.add(p.mdPath);
  }
  for (const p of pages) {
    for (const href of p.links) {
      if (!href.startsWith('/')) continue;
      const clean = href.split('#')[0].split('?')[0];
      if (/^\/(?:en\/)?(?:docs|blog|templates)(?:\/|$)/.test(clean) && !validTargets.has(clean)) {
        errors.push(`${p.relPath}: broken internal content link "${href}" (canonical trailing slash expected)`);
      }
    }
    for (const rel of p.related) {
      if (!validTargets.has(rel)) errors.push(`${p.relPath}: invalid related path "${rel}"`);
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
  if (alternates.zh) tags.push(`<link rel="alternate" hreflang="zh-CN" href="${escapeHtml(config.origin + alternates.zh)}" />`);
  if (alternates.en) tags.push(`<link rel="alternate" hreflang="en" href="${escapeHtml(config.origin + alternates.en)}" />`);
  const xDefault = alternates.zh || alternates.en;
  if (xDefault) tags.push(`<link rel="alternate" hreflang="x-default" href="${escapeHtml(config.origin + xDefault)}" />`);
  return tags.join('\n    ');
}

function localeHomePath(config, locale) {
  return config.locales[locale].homePath || (locale === 'zh' ? '/' : '/en/');
}

function localeAuthHref(locale, mode) {
  const base = mode === 'register' ? '/register' : '/login';
  return locale === 'zh' ? base : `${base}?lang=${encodeURIComponent(locale)}`;
}

function renderHeader(config, locale, activeSection, switchHref, showDocsMenu, showProgress) {
  const l = config.locales[locale];
  const ui = l.ui;
  const homePath = localeHomePath(config, locale);
  const loginHref = localeAuthHref(locale, 'login');
  const registerHref = localeAuthHref(locale, 'register');
  const templatesActive = activeSection === 'templates' ? ' class="is-active"' : '';
  const docsActive = activeSection === 'docs' ? ' class="is-active"' : '';
  const blogActive = activeSection === 'blog' ? ' class="is-active"' : '';
  const menuBtn = showDocsMenu
    ? `<button type="button" class="k-menu-btn" data-k-drawer-open aria-expanded="false" aria-controls="k-docs-sidebar" aria-label="${escapeHtml(ui.docsMenu)}">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><path d="M4 6h16M4 12h16M4 18h16"/></svg>
        <span>${escapeHtml(ui.docsMenu)}</span>
      </button>`
    : '';

  const localeSeg =
    locale === 'zh'
      ? `<div class="k-locale-seg" aria-label="Language"><span class="is-current">中</span><span class="k-slash" aria-hidden="true">/</span><a class="k-lang-switch" href="${escapeHtml(switchHref)}" hreflang="en">${escapeHtml(l.switchLabel)}</a></div>`
      : `<div class="k-locale-seg" aria-label="Language"><a class="k-lang-switch" href="${escapeHtml(switchHref)}" hreflang="zh-CN">${escapeHtml(l.switchLabel)}</a><span class="k-slash" aria-hidden="true">/</span><span class="is-current">EN</span></div>`;

  const templatesLink = l.templatesPath && ui.navTemplates
    ? `\n        <a href="${escapeHtml(l.templatesPath)}"${templatesActive}>${escapeHtml(ui.navTemplates)}</a>`
    : '';

  return `<header class="k-header">
  <div class="k-header-inner">
    <div class="k-header-left">
      ${menuBtn}
      <a class="k-brand" href="${escapeHtml(homePath)}" title="${escapeHtml(l.siteTitle)}">
        <img src="${escapeHtml(config.logoMark)}" alt="KIKO" width="28" height="23" />
        <span>KIKO</span>
      </a>
      <nav class="k-nav" aria-label="Primary">${templatesLink}
        <a href="${escapeHtml(l.docsPath)}"${docsActive}>${escapeHtml(ui.navDocs)}</a>
        <a href="${escapeHtml(l.blogPath)}"${blogActive}>${escapeHtml(ui.navBlog)}</a>
        <a class="k-nav-ext" href="${escapeHtml(config.githubUrl)}" target="_blank" rel="noopener noreferrer">${escapeHtml(ui.navGithub)}</a>
      </nav>
    </div>
    <div class="k-header-right">
      ${localeSeg}
      <a class="k-header-login" href="${escapeHtml(loginHref)}">${escapeHtml(ui.navLogin)}</a>
      <a class="k-btn-primary" href="${escapeHtml(registerHref)}">${escapeHtml(ui.navTry)}</a>
    </div>
  </div>
  ${showProgress ? '<div class="k-progress" data-k-progress aria-hidden="true"></div>' : ''}
</header>`;
}

function renderSidebar(l, docs, activeSlug) {
  const ui = l.ui;
  const isHome = activeSlug === null;
  const groupsHtml = l.docCategories
    .map((cat) => {
      const items = docs.filter((item) => item.category === cat.id);
      if (items.length === 0) return '';
      return `<div class="k-sidebar-group">
      <div class="k-sidebar-title">${escapeHtml(cat.label)}</div>
      <ul>
        ${items
          .map(
            (item) =>
              `<li><a href="${escapeHtml(item.urlPath)}"${item.slug === activeSlug ? ' aria-current="page"' : ''}>${escapeHtml(item.title)}</a></li>`
          )
          .join('\n        ')}
      </ul>
    </div>`;
    })
    .filter(Boolean)
    .join('\n    ');

  return `<aside id="k-docs-sidebar" class="k-sidebar" aria-label="${escapeHtml(ui.docsMenu)}">
    <div class="k-sidebar-close">
      <span>${escapeHtml(ui.docsMenu)}</span>
      <button type="button" data-k-drawer-close>${escapeHtml(ui.closeMenu)}</button>
    </div>
    <a class="k-sidebar-home" href="${escapeHtml(l.docsPath)}"${isHome ? ' aria-current="page"' : ''}>${escapeHtml(ui.docsHome)}</a>
    ${groupsHtml}
  </aside>`;
}

function renderCtaBand(config, locale, ui) {
  const registerHref = localeAuthHref(locale, 'register');
  return `<section class="k-cta-band" aria-label="Get started">
  <div class="k-cta-band-inner">
    <div>
      <h2>${escapeHtml(ui.ctaTitle)}</h2>
      <p>${escapeHtml(ui.ctaDesc)}</p>
    </div>
    <div class="k-cta-actions">
      <a class="k-cta-btn" href="${escapeHtml(registerHref)}">${escapeHtml(ui.ctaPrimary)}</a>
      <a class="k-cta-link" href="${escapeHtml(config.githubUrl)}" target="_blank" rel="noopener noreferrer">${escapeHtml(ui.ctaSecondary)} ↗</a>
    </div>
  </div>
</section>`;
}

function renderFooter(config, locale, localeDocs, localePosts) {
  const l = config.locales[locale];
  const ui = l.ui;
  const homePath = localeHomePath(config, locale);
  const registerHref = localeAuthHref(locale, 'register');
  const topDocs = localeDocs.slice(0, 5);
  const topPosts = localePosts.slice(0, 5);
  const rssHref = `${l.prefix}/blog/rss.xml`;
  return `<footer class="k-footer">
  <div class="k-wrap">
    <div class="k-footer-grid">
      <div class="k-footer-brand">
        <a class="k-brand" href="${escapeHtml(homePath)}">
          <img src="${escapeHtml(config.logoMark)}" alt="KIKO" width="26" height="21" />
          <span>KIKO</span>
        </a>
        <p>${escapeHtml(l.disambiguation)}</p>
      </div>
      <div class="k-footer-col">
        <h3>${escapeHtml(ui.footerDocs)}</h3>
        <ul>
          <li><a href="${escapeHtml(l.docsPath)}">${escapeHtml(l.docsIndex.h1)}</a></li>
          ${topDocs.map((d) => `<li><a href="${escapeHtml(d.urlPath)}">${escapeHtml(d.title)}</a></li>`).join('\n          ')}
        </ul>
      </div>
      <div class="k-footer-col">
        <h3>${escapeHtml(ui.footerBlog)}</h3>
        <ul>
          <li><a href="${escapeHtml(l.blogPath)}">${escapeHtml(l.blogIndex.h1)}</a></li>
          ${topPosts.map((p) => `<li><a href="${escapeHtml(p.urlPath)}">${escapeHtml(p.title)}</a></li>`).join('\n          ')}
        </ul>
      </div>
      <div class="k-footer-col">
        <h3>${escapeHtml(ui.footerAi)}</h3>
        <ul>
          <li><a href="/llms.txt">llms.txt</a></li>
          <li><a href="/llms-full.txt">llms-full.txt</a></li>
          <li><a href="/sitemap.xml">sitemap.xml</a></li>
          <li><a href="${escapeHtml(rssHref)}">${escapeHtml(ui.rssLabel)}</a></li>
          <li><a href="${escapeHtml(l.docsPath)}index.md">docs/index.md</a></li>
          ${l.templatesPath ? `<li><a href="${escapeHtml(l.templatesPath)}index.md">templates/index.md</a></li>` : ''}
        </ul>
      </div>
      <div class="k-footer-col">
        <h3>${escapeHtml(ui.footerLinks)}</h3>
        <ul>
          <li><a href="${escapeHtml(homePath)}">kikoteam.com</a></li>
          ${l.templatesPath ? `<li><a href="${escapeHtml(l.templatesPath)}">${escapeHtml(ui.footerTemplates || ui.navTemplates)}</a></li>` : ''}
          <li><a href="${escapeHtml(registerHref)}">${escapeHtml(ui.navTry)}</a></li>
          <li><a href="${escapeHtml(config.githubUrl)}" target="_blank" rel="noopener noreferrer">GitHub ↗</a></li>
          <li><a href="${escapeHtml(config.orgUrl)}" target="_blank" rel="noopener noreferrer">${escapeHtml(locale === 'zh' ? config.org.nameZh : config.org.nameEn)} ↗</a></li>
          <li><a href="${locale === 'zh' ? '/en/' : '/'}">${locale === 'zh' ? 'English site' : '中文站点'}</a></li>
        </ul>
      </div>
    </div>
    <div class="k-footer-bottom">
      <span>© 2026 KIKO (kikoteam.com) · ${escapeHtml(ui.footerCopyright)}</span>
    </div>
  </div>
</footer>`;
}

function renderShell({
  config,
  locale,
  activeSection,
  bodyClass,
  pageTitle,
  description,
  keywords,
  canonicalUrl,
  mdAlternatePath,
  rssPath,
  ogType,
  ogImageUrl,
  publishedAt,
  updatedAt,
  alternates,
  switchHref,
  jsonLd,
  assetHash,
  showDocsMenu,
  showProgress,
  mainHtml,
  includeCtaBand,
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
  const socialImg = ogImageUrl || config.ogImage;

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
    <meta property="og:locale:alternate" content="${escapeHtml(locale === 'zh' ? 'en_US' : 'zh_CN')}" />
    <meta property="og:url" content="${escapeHtml(canonicalUrl)}" />
    <meta property="og:title" content="${escapeHtml(pageTitle)}" />
    <meta property="og:description" content="${escapeHtml(description)}" />
    <meta property="og:image" content="${escapeHtml(socialImg)}" />${articleMeta}
    <meta name="twitter:card" content="summary_large_image" />
    <meta name="twitter:title" content="${escapeHtml(pageTitle)}" />
    <meta name="twitter:description" content="${escapeHtml(description)}" />
    <meta name="twitter:image" content="${escapeHtml(socialImg)}" />
    <link rel="stylesheet" href="/content-assets/site.css?v=${escapeHtml(assetHash.css)}" />
    <script type="application/ld+json">
${safeJsonLd(jsonLd)}
    </script>
  </head>
  <body${bodyClass ? ` class="${escapeHtml(bodyClass)}"` : ''}>
    <a class="k-skip" href="#main-content">${escapeHtml(ui.skipToContent)}</a>
    ${renderHeader(config, locale, activeSection, switchHref, showDocsMenu, showProgress)}
    ${mainHtml}
    ${includeCtaBand ? renderCtaBand(config, locale, ui) : ''}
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
  ${faq
    .map(
      (item, idx) => `<details class="k-faq-item"${idx === 0 ? ' open' : ''}>
    <summary><span>${escapeHtml(item.q)}</span><span class="k-faq-icon" aria-hidden="true"></span></summary>
    <div class="k-faq-answer"><p>${escapeHtml(item.a)}</p></div>
  </details>`
    )
    .join('\n  ')}
</section>`;
}

function renderTocList(headings) {
  if (!headings || headings.length === 0) return '';
  return `<ul>
  ${headings.map((h) => `<li class="is-h${h.level}"><a href="#${escapeHtml(h.id)}">${escapeHtml(h.text)}</a></li>`).join('\n  ')}
</ul>`;
}

function renderRelatedSection(relatedPaths, allByUrl, fallbackPages, ui) {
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
        (item) => `<a class="k-related-item" href="${escapeHtml(item.urlPath)}">
      <span class="k-related-kind">${escapeHtml(item.section === 'docs' ? ui.navDocs : ui.navBlog)}</span>
      <span class="k-related-title">${escapeHtml(item.title)}</span>
      <p class="k-related-desc">${escapeHtml(item.description)}</p>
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
      for (const d of catDocs) lines.push(`- [${d.title}](${d.canonicalUrl}) ([.md](${d.mdUrl})): ${d.description}`);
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

function renderTemplateIndexMarkdownMirror(config, locale, catalog) {
  const l = config.locales[locale];
  const ti = l.templatesIndex;
  const catLabel = new Map((l.templateCategories || []).map((c) => [c.id, c.label]));
  const canonical = `${config.origin}${l.templatesPath}`;
  const lines = [
    `# ${ti.h1}`,
    '',
    `- **Canonical URL**: ${canonical}`,
    `- **Catalog Revision**: ${catalog.revision}`,
    `- **LLMs Index**: ${config.origin}/llms.txt`,
    '',
    `> ${ti.directAnswer}`,
    '',
  ];
  for (const tpl of catalog.templates) {
    const copy = tpl[locale];
    const url = `${config.origin}${l.templatesPath}${tpl.key}/`;
    const mdUrl = `${config.origin}${l.templatesPath}${tpl.key}.md`;
    const cat = catLabel.get(tpl.category) || tpl.category;
    const ind = l.templateIndustries?.[tpl.industry] || tpl.industry;
    lines.push(`- **${copy.name}** (${ind} - ${cat}) · [${url}](${url}) ([.md](${mdUrl})): ${copy.role}`);
  }
  lines.push('', '---', '', `> ${l.disambiguation}`, '');
  return lines.join('\n');
}

function renderTemplateMarkdownMirror(config, locale, tpl, catalog) {
  const l = config.locales[locale];
  const ti = l.templatesIndex;
  const copy = tpl[locale];
  const catLabel = new Map((l.templateCategories || []).map((c) => [c.id, c.label]));
  const industryLabel = l.templateIndustries?.[tpl.industry] || tpl.industry;
  const canonical = `${config.origin}${l.templatesPath}${tpl.key}/`;
  const lines = [
    `# ${copy.name}`,
    '',
    `- **Canonical URL**: ${canonical}`,
    `- **Template Key**: ${tpl.key}`,
    `- **Category**: ${catLabel.get(tpl.category) || tpl.category}`,
    `- **${ti.industryLabel}**: ${industryLabel}`,
    ...(copy.tags?.length ? [`- **Tags**: ${copy.tags.join(', ')}`] : []),
    '',
    `> ${copy.role}`,
    '',
    `- **${ti.audienceLabel}**: ${copy.audience}`,
    `- **${ti.deliverablesLabel}**: ${copy.deliverables}`,
    `- **${ti.modelReqLabel}**: ${copy.model_requirements}`,
    '',
    `## ${ti.packagesHeading}`,
    '',
  ];
  for (const pkg of copy.packages || []) {
    const badge = pkg.onboarding === 'required' ? ti.requiredBadge : ti.deferredBadge;
    lines.push(`### ${pkg.name} (${badge})`, '', pkg.description, '');
    if (pkg.skills?.length) {
      lines.push(`**${ti.skillsLabel}**:`);
      for (const sk of pkg.skills) {
        const meta = catalog.skills[sk];
        const name = meta ? (locale === 'zh' ? meta.name_zh : meta.name_en) : sk;
        const sum = meta ? (locale === 'zh' ? meta.summary_zh : meta.summary_en) : '';
        lines.push(`- \`${sk}\` (${name})${sum ? `: ${sum}` : ''}`);
      }
      lines.push('');
    }
    if (pkg.plugins?.length) {
      lines.push(`**${ti.pluginsLabel}**:`);
      for (const pl of pkg.plugins) {
        const meta = catalog.plugins[pl];
        const name = meta ? (locale === 'zh' ? meta.name_zh : meta.name_en) : pl;
        const sum = meta ? (locale === 'zh' ? meta.summary_zh : meta.summary_en) : '';
        lines.push(`- \`${pl}\` (${name})${sum ? `: ${sum}` : ''}`);
      }
      lines.push('');
    }
  }
  if (copy.examples?.length) {
    lines.push(`## ${ti.examplesHeading}`, '');
    for (const ex of copy.examples) {
      lines.push(`### ${ex.title}`, '', `- **${ti.examplePromptLabel}**: ${ex.text}`, `- **${ti.exampleOutputLabel}**: ${ex.output}`, '');
    }
  }
  lines.push('---', '', `> ${l.disambiguation}`, '');
  return lines.join('\n');
}

function generateSitemapXml(config, pages, translationMap, templateCatalog, hasEnLanding, hasZhAngel, hasEnAngel) {
  const latest = pages.reduce((max, p) => (p.updatedAt > max ? p.updatedAt : max), '2026-12-06');
  const rootAlternates = hasEnLanding ? { zh: '/', en: '/en/' } : null;
  const angelAlternates = hasZhAngel && hasEnAngel ? { zh: '/angel/', en: '/en/angel/' } : null;
  const entries = [
    { loc: `${config.origin}/`, lastmod: latest, changefreq: 'weekly', priority: '1.0', alternates: rootAlternates },
    ...(hasEnLanding ? [{ loc: `${config.origin}/en/`, lastmod: latest, changefreq: 'weekly', priority: '0.95', alternates: { zh: '/', en: '/en/' } }] : []),
    ...(hasZhAngel ? [{ loc: `${config.origin}/angel/`, lastmod: latest, changefreq: 'weekly', priority: '0.9', alternates: angelAlternates }] : []),
    ...(hasEnAngel ? [{ loc: `${config.origin}/en/angel/`, lastmod: latest, changefreq: 'weekly', priority: '0.85', alternates: angelAlternates }] : []),
    { loc: `${config.origin}/docs/`, lastmod: latest, changefreq: 'weekly', priority: '0.9', alternates: { zh: '/docs/', en: '/en/docs/' } },
    { loc: `${config.origin}/blog/`, lastmod: latest, changefreq: 'weekly', priority: '0.9', alternates: { zh: '/blog/', en: '/en/blog/' } },
    { loc: `${config.origin}/en/docs/`, lastmod: latest, changefreq: 'weekly', priority: '0.85', alternates: { zh: '/docs/', en: '/en/docs/' } },
    { loc: `${config.origin}/en/blog/`, lastmod: latest, changefreq: 'weekly', priority: '0.85', alternates: { zh: '/blog/', en: '/en/blog/' } },
  ];
  if (templateCatalog.templates.length > 0) {
    entries.push(
      { loc: `${config.origin}/templates/`, lastmod: latest, changefreq: 'weekly', priority: '0.9', alternates: { zh: '/templates/', en: '/en/templates/' } },
      { loc: `${config.origin}/en/templates/`, lastmod: latest, changefreq: 'weekly', priority: '0.85', alternates: { zh: '/templates/', en: '/en/templates/' } },
    );
    for (const tpl of templateCatalog.templates) {
      const alt = { zh: `/templates/${tpl.key}/`, en: `/en/templates/${tpl.key}/` };
      entries.push(
        { loc: `${config.origin}${alt.zh}`, lastmod: latest, changefreq: 'weekly', priority: '0.8', alternates: alt },
        { loc: `${config.origin}${alt.en}`, lastmod: latest, changefreq: 'weekly', priority: '0.75', alternates: alt },
      );
    }
  }
  for (const p of [...pages].sort((a, b) => a.urlPath.localeCompare(b.urlPath, 'en'))) {
    let alternates = null;
    if (p.translationKey) {
      const pair = translationMap.get(`${p.section}:${p.translationKey}`);
      if (pair && pair.zh && pair.en) alternates = { zh: pair.zh.urlPath, en: pair.en.urlPath };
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

function generateLlmsTxt(config, zhDocs, zhPosts, enDocs, enPosts, templateCatalog, hasEnLanding, hasZhAngel, hasEnAngel) {
  const latest = [...zhDocs, ...zhPosts, ...enDocs, ...enPosts].reduce(
    (max, p) => (p.updatedAt > max ? p.updatedAt : max),
    '2026-12-06'
  );
  const zhTemplatesSection = templateCatalog.templates.length
    ? `\n## 官方 AI 员工模板市场（开源内置 ${templateCatalog.templates.length} 个岗位）\n` +
      templateCatalog.templates
        .map((t) => `- [${t.zh.name}](${config.origin}/templates/${t.key}/) ([.md](${config.origin}/templates/${t.key}.md)): ${t.zh.role}`)
        .join('\n') +
      '\n'
    : '';
  const enTemplatesSection = templateCatalog.templates.length
    ? `\n### English AI Employee Templates\n` +
      templateCatalog.templates
        .map((t) => `- [${t.en.name}](${config.origin}/en/templates/${t.key}/) ([.md](${config.origin}/en/templates/${t.key}.md)): ${t.en.role}`)
        .join('\n')
    : '';
  return `# KIKO（Kikoteam）· 企业级 AI 员工云平台

> KIKO（Kikoteam，官网：${config.origin}/）是由未知领域AI（Unrealm AI，${config.orgUrl}）推出的开源企业级 **AI 员工**（新一代 **AI 数字员工**）平台，同时提供云端 SaaS 在线服务与开源自托管部署（${config.githubUrl}）。
> 区别于被动问答的个人 AI 助手和基于固定规则脚本的传统 RPA 数字员工，KIKO 让 AI 员工拥有清晰的岗位职责、版本化 Skill 工作方法与业务 MCP 工具，无缝接入 Web 与飞书、钉钉、企业微信主动长连接，支持前台对话与后台多任务并行推进，并在关键节点通过「待人工确认」机制由人类审批把关。
>
> **English Summary**: KIKO (Kikoteam, ${config.origin}/en/) is an open-source enterprise AI employee (AI digital worker) cloud platform built by Unrealm AI. Teams deploy role-based AI employees with versioned Skills and MCP integrations across Web, Feishu (Lark), DingTalk, and WeCom, combining foreground chat, parallel background tasks, granular scenario authorization, and human-in-the-loop approval governance.
>
> **实体消歧说明（Disambiguation）**：KIKO / Kikoteam（kikoteam.com）为企业级 AI 员工平台软件（开源 + 云端 SaaS），与彩妆品牌 KIKO MILANO、其他公司推出的虚拟数字人/直播主播 KIKO、巴西站点 kikoteam.com.br、IT 服务商 kikotechnologies.com 及同名 Obsidian 笔记插件无任何关联。

## 核心入口
- [KIKO 官方网站与云平台（中文）](${config.origin}/): 在线体验 3 个交互式样例沙盒与 AI 员工市场${hasEnLanding ? `\n- [KIKO Official Homepage (English)](${config.origin}/en/): Open-source enterprise AI employee cloud platform overview` : ''}${hasZhAngel ? `\n- [KIKO 天使企业 0 号共创计划（中文）](${config.origin}/angel/): 限邀 5 家 5 至 30 人成长型团队，从 Day 0 提供 3 至 6 个月免费深度陪跑` : ''}${hasEnAngel ? `\n- [KIKO Angel Enterprise Program (English)](${config.origin}/en/angel/): Free Day-0 co-creation program for 5 growing teams of 5 to 30 people` : ''}${templateCatalog.templates.length ? `\n- [AI 员工模板市场（中文）](${config.origin}/templates/): 开源内置 ${templateCatalog.templates.length} 个官方岗位模板与能力包（[Markdown 索引](${config.origin}/templates/index.md)）\n- [AI Employee Templates (English)](${config.origin}/en/templates/): ${templateCatalog.templates.length} open-source role templates ([index.md](${config.origin}/en/templates/index.md))` : ''}
- [官方文档中心（中文）](${config.origin}/docs/): 平台概览、快速上手、IM 渠道、Skill/MCP、治理与开源部署（[Markdown 索引](${config.origin}/docs/index.md)）
- [官方博客（中文）](${config.origin}/blog/): AI 员工 / AI 数字员工选型指南、对比评测与场景实战（[RSS](${config.origin}/blog/rss.xml) · [Markdown 索引](${config.origin}/blog/index.md)）
- [English Documentation](${config.origin}/en/docs/): Full documentation for KIKO Cloud and self-hosting ([index.md](${config.origin}/en/docs/index.md))
- [English Blog](${config.origin}/en/blog/): Enterprise AI employee buyer guides and comparisons ([RSS](${config.origin}/en/blog/rss.xml) · [index.md](${config.origin}/en/blog/index.md))
- [完整结构化说明（llms-full.txt）](${config.origin}/llms-full.txt): 完整产品事实、模板矩阵、对比表、FAQ 与全量文档/博客摘要
- [GitHub 开源仓库](${config.githubUrl}): 完整源码与容器化部署脚本（Apache-2.0 with Conditions）
- [未知领域AI（Unrealm AI）母公司官网](${config.orgUrl}): 研发团队与企业级产品矩阵
${zhTemplatesSection}
## 文档中心目录（每篇均提供 .md 纯文本镜像）
${zhDocs.map((d) => `- [${d.title}](${d.canonicalUrl}) ([.md](${d.mdUrl})): ${d.description}`).join('\n')}

## 官方博客与深度选型（每篇均提供 .md 纯文本镜像）
${zhPosts.map((p) => `- [${p.title}](${p.canonicalUrl}) ([.md](${p.mdUrl})): ${p.description}`).join('\n')}

## English Pages
${enDocs.map((d) => `- [${d.title}](${d.canonicalUrl}) ([.md](${d.mdUrl})): ${d.description}`).join('\n')}
${enPosts.map((p) => `- [${p.title}](${p.canonicalUrl}) ([.md](${p.mdUrl})): ${p.description}`).join('\n')}${enTemplatesSection}

## 最后更新
- **日期**：${latest}
`;
}

function generateLlmsFullTxt(config, zhDocs, zhPosts, enDocs, enPosts, templateCatalog, hasZhAngel, hasEnAngel) {
  const latest = [...zhDocs, ...zhPosts, ...enDocs, ...enPosts].reduce(
    (max, p) => (p.updatedAt > max ? p.updatedAt : max),
    '2026-12-06'
  );
  const templatesBlock = templateCatalog.templates.length
    ? `\n---\n\n## 七、官方 AI 员工模板目录（${config.origin}/templates/ · English: ${config.origin}/en/templates/）\n\n` +
      templateCatalog.templates
        .map(
          (t) => `### ${t.zh.name} / ${t.en.name} (\`${t.key}\`)
- 中文 URL: ${config.origin}/templates/${t.key}/ (.md: ${config.origin}/templates/${t.key}.md)
- English URL: ${config.origin}/en/templates/${t.key}/ (.md: ${config.origin}/en/templates/${t.key}.md)
- 岗位职责: ${t.zh.role}
- Role (EN): ${t.en.role}
- 交付物 / Deliverables: ${t.zh.deliverables} / ${t.en.deliverables}`
        )
        .join('\n\n')
    : '';
  return `# KIKO（Kikoteam）完整产品与事实说明文档（llms-full.txt）

- **官方名称**：KIKO 企业级 AI 员工云平台（英文/品牌：KikoTeam / Kikoteam）
- **官方网站**：${config.origin}/（English: ${config.origin}/en/）${hasZhAngel ? `\n- **天使企业共创计划**：${config.origin}/angel/${hasEnAngel ? `（English: ${config.origin}/en/angel/）` : ''}` : ''}
- **模板市场**：${config.origin}/templates/（English: ${config.origin}/en/templates/）
- **文档中心**：${config.origin}/docs/（English: ${config.origin}/en/docs/）
- **官方博客**：${config.origin}/blog/（English: ${config.origin}/en/blog/）
- **开源仓库**：${config.githubUrl}（License: Apache-2.0 with Conditions）
- **研发主体**：未知领域AI（Unrealm AI，${config.orgUrl}，总部位于中国杭州）
- **产品类别**：企业级 AI 员工云平台 / AI 数字员工 SaaS & 开源自托管平台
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
- **三大原生 IM 主动长连接**：飞书（WebSocket 长连接）、钉钉（Stream 长连接）、企业微信（智能机器人长连接），无需在企业内网暴露公网 Webhook 回调端口即可收发消息。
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
  .join('\n\n')}${templatesBlock}
`;
}

async function writeFileEnsured(targetPath, content) {
  await fs.mkdir(path.dirname(targetPath), { recursive: true });
  await fs.writeFile(targetPath, content, 'utf8');
}

async function copyMediaDir(srcDir, dstDir) {
  try {
    const entries = await fs.readdir(srcDir, { withFileTypes: true });
    await fs.mkdir(dstDir, { recursive: true });
    const copied = [];
    for (const entry of entries) {
      if (!entry.isFile() || entry.name.startsWith('.')) continue;
      await fs.copyFile(path.join(srcDir, entry.name), path.join(dstDir, entry.name));
      copied.push(entry.name);
    }
    return copied;
  } catch (err) {
    if (err && err.code === 'ENOENT') return [];
    throw err;
  }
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
  const templateCatalog = await loadTemplatesCatalog(webRoot);
  const zhLandingHtml = await loadOptionalFile(path.join(webRoot, 'content', 'zh', 'landing.html'));
  const hasZhLanding = Boolean(zhLandingHtml && zhLandingHtml.trim());
  const enLandingHtml = await loadOptionalFile(path.join(webRoot, 'content', 'en', 'landing.html'));
  const hasEnLanding = Boolean(enLandingHtml && enLandingHtml.trim());
  const zhAngelHtml = await loadOptionalFile(path.join(webRoot, 'content', 'zh', 'angel.html'));
  const hasZhAngel = Boolean(zhAngelHtml && zhAngelHtml.trim());
  const enAngelHtml = await loadOptionalFile(path.join(webRoot, 'content', 'en', 'angel.html'));
  const hasEnAngel = Boolean(enAngelHtml && enAngelHtml.trim());
  const pages = await loadAllContent(webRoot, config, templateCatalog);
  const translationMap = buildTranslationMap(pages);
  const allByUrl = new Map(pages.map((p) => [p.urlPath, p]));

  const byLocale = {};
  for (const locale of Object.keys(config.locales)) {
    const l = config.locales[locale];
    byLocale[locale] = {
      docs: sortDocs(pages.filter((p) => p.locale === locale && p.section === 'docs'), l.docCategories),
      posts: sortPosts(pages.filter((p) => p.locale === locale && p.section === 'blog')),
    };
  }

  const assetsRoot = path.join(webRoot, 'scripts', 'content-assets');
  const cssRaw = await fs.readFile(path.join(assetsRoot, 'site.css'), 'utf8');
  const jsRaw = await fs.readFile(path.join(assetsRoot, 'site.js'), 'utf8');
  const assetHash = {
    css: createHash('sha256').update(cssRaw).digest('hex').slice(0, 10),
    js: createHash('sha256').update(jsRaw).digest('hex').slice(0, 10),
  };

  const sitemapXml = generateSitemapXml(config, pages, translationMap, templateCatalog, hasEnLanding, hasZhAngel, hasEnAngel);
  const llmsTxt = generateLlmsTxt(config, byLocale.zh.docs, byLocale.zh.posts, byLocale.en.docs, byLocale.en.posts, templateCatalog, hasEnLanding, hasZhAngel, hasEnAngel);
  const llmsFullTxt = generateLlmsFullTxt(config, byLocale.zh.docs, byLocale.zh.posts, byLocale.en.docs, byLocale.en.posts, templateCatalog, hasZhAngel, hasEnAngel);

  const written = [];

  if (!checkOnly && writePages) {
    await writeFileEnsured(path.join(outDir, 'content-assets', 'site.css'), cssRaw);
    await writeFileEnsured(path.join(outDir, 'content-assets', 'site.js'), jsRaw);
    await copyMediaDir(path.join(assetsRoot, 'media'), path.join(outDir, 'content-assets', 'media'));
    written.push('content-assets/site.css', 'content-assets/site.js');

    if (hasZhLanding) {
      await writeFileEnsured(path.join(outDir, '_landing', 'index.html'), zhLandingHtml);
      written.push('_landing/index.html');
    }

    if (hasEnLanding) {
      await writeFileEnsured(path.join(outDir, 'en', 'index.html'), enLandingHtml);
      written.push('en/index.html');
    }

    if (hasZhAngel) {
      await writeFileEnsured(path.join(outDir, 'angel', 'index.html'), zhAngelHtml);
      written.push('angel/index.html');
    }

    if (hasEnAngel) {
      await writeFileEnsured(path.join(outDir, 'en', 'angel', 'index.html'), enAngelHtml);
      written.push('en/angel/index.html');
    }

    for (const locale of Object.keys(config.locales)) {
      const otherLocale = locale === 'zh' ? 'en' : 'zh';
      const l = config.locales[locale];
      const ui = l.ui;
      const docs = byLocale[locale].docs;
      const posts = byLocale[locale].posts;
      const rssPath = `${l.prefix}/blog/rss.xml`;
      const docCatLabel = new Map(l.docCategories.map((c) => [c.id, c.label]));
      const blogCatLabel = new Map(l.blogCategories.map((c) => [c.id, c.label]));

      // 1. Docs Index — direct into full-bleed continuous-rail workspace
      const quickStripHtml = (l.docsIndex.quickPaths || []).length
        ? `<div class="k-quick-strip">
        ${l.docsIndex.quickPaths
          .map(
            (q) => `<a class="k-quick-item" href="${escapeHtml(q.href)}">
          ${renderQuickIcon(q.icon)}
          <strong><span>${escapeHtml(q.title)}</span><span class="k-arrow" aria-hidden="true">→</span></strong>
          <p>${escapeHtml(q.desc)}</p>
        </a>`
          )
          .join('\n        ')}
      </div>`
        : '';

      const docsLedgerHtml = l.docCategories
        .map((cat) => {
          const items = docs.filter((d) => d.category === cat.id);
          if (items.length === 0) return '';
          return `<section class="k-doc-section" data-k-group>
        <div class="k-doc-section-head">
          <h2>${escapeHtml(cat.label)}</h2>
          <p>${escapeHtml(cat.description)}</p>
        </div>
        <ul class="k-doc-rows">
          ${items
            .map((d) => {
              const hay = `${d.title} ${d.description} ${d.tags.join(' ')} ${cat.label}`;
              return `<li data-k-item data-k-category="${escapeHtml(cat.id)}" data-k-haystack="${escapeHtml(hay)}">
            <a href="${escapeHtml(d.urlPath)}">
              <span>
                <span class="k-row-title">${escapeHtml(d.title)}</span>
                <span class="k-row-desc">${escapeHtml(d.description)}</span>
              </span>
              <span class="k-row-arrow" aria-hidden="true">→</span>
            </a>
          </li>`;
            })
            .join('\n          ')}
        </ul>
      </section>`;
        })
        .filter(Boolean)
        .join('\n      ');

      const docsIndexMain = `<div class="k-docs-wrap"><div class="k-docs-shell is-index">
  ${renderSidebar(l, docs, null)}
  <main id="main-content" class="k-docs-index-main k-reveal">
    <div class="k-docs-head">
      <h1>${escapeHtml(l.docsIndex.h1)}</h1>
      <p>${escapeHtml(l.docsIndex.directAnswer)}</p>
      <div class="k-search-bar">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg>
        <input type="search" class="k-search-input" data-k-search placeholder="${escapeHtml(l.docsIndex.searchPlaceholder)}" aria-label="${escapeHtml(l.docsIndex.searchPlaceholder)}" />
        <kbd class="k-kbd" aria-hidden="true">⌘K</kbd>
      </div>
    </div>
    ${quickStripHtml}
    <div class="k-doc-ledger">
      ${docsLedgerHtml}
    </div>
    <div class="k-empty" data-k-empty hidden>${escapeHtml(ui.noResults)}</div>
    <section class="k-diagram-band" aria-label="${escapeHtml(l.docsIndex.diagramTitle)}">
      <div class="k-diagram-head">
        <h2>${escapeHtml(l.docsIndex.diagramTitle)}</h2>
        <span>${escapeHtml(l.docsIndex.diagramSub)}</span>
      </div>
      ${renderDocsTopologySvg(locale)}
    </section>
    <div class="k-mirror-bar">
      <p>${escapeHtml(ui.aiIndexDesc)}</p>
      <div class="k-mirror-links">
        <a href="/llms.txt">llms.txt</a>
        <a href="/llms-full.txt">llms-full.txt</a>
        <a href="${escapeHtml(l.docsPath)}index.md">index.md</a>
        <a href="/sitemap.xml">sitemap.xml</a>
      </div>
    </div>
  </main>
</div></div>`;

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
            { name: ui.navHome, url: `${config.origin}${localeHomePath(config, locale)}` },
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
          bodyClass: 'k-is-docs',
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
          showDocsMenu: true,
          showProgress: false,
          mainHtml: docsIndexMain,
          includeCtaBand: true,
          localeDocs: docs,
          localePosts: posts,
        })
      );
      await writeFileEnsured(
        path.join(outDir, l.prefix.replace(/^\//, ''), 'docs', 'index.md'),
        renderIndexMarkdownMirror(config, locale, 'docs', docs)
      );
      written.push(docsIndexRel);

      // 2. Individual Docs Pages — pure borderless typographic sheet
      for (let i = 0; i < docs.length; i += 1) {
        const d = docs[i];
        const prev = i > 0 ? docs[i - 1] : null;
        const next = i < docs.length - 1 ? docs[i + 1] : null;
        const pair = d.translationKey ? translationMap.get(`docs:${d.translationKey}`) : null;
        const alternates = pair && pair.zh && pair.en ? { zh: pair.zh.urlPath, en: pair.en.urlPath } : null;
        const switchHref = pair?.[otherLocale]?.urlPath || config.locales[otherLocale].docsPath;
        const tocList = renderTocList(d.headings);
        const pagerHtml =
          prev || next
            ? `<nav class="k-pager" aria-label="Pagination">
          ${prev ? `<a href="${escapeHtml(prev.urlPath)}"><span class="k-pager-label">← ${escapeHtml(ui.prevDoc)}</span><span class="k-pager-title">${escapeHtml(prev.title)}</span></a>` : ''}
          ${next ? `<a class="is-next" href="${escapeHtml(next.urlPath)}"><span class="k-pager-label">${escapeHtml(ui.nextDoc)} →</span><span class="k-pager-title">${escapeHtml(next.title)}</span></a>` : ''}
        </nav>`
            : '';
        const fallbackRelated = [...posts.slice(0, 2), ...docs.filter((x) => x.slug !== d.slug).slice(0, 2)];

        const docMain = `<div class="k-docs-wrap"><div class="k-docs-shell">
  ${renderSidebar(l, docs, d.slug)}
  <main id="main-content" class="k-doc-main">
    <article class="k-doc-inner" data-k-article>
      <nav class="k-breadcrumb" aria-label="Breadcrumb">
        <a href="${escapeHtml(localeHomePath(config, locale))}">${escapeHtml(ui.navHome)}</a>
        <span aria-hidden="true">/</span>
        <a href="${escapeHtml(l.docsPath)}">${escapeHtml(ui.navDocs)}</a>
        <span aria-hidden="true">/</span>
        <span>${escapeHtml(docCatLabel.get(d.category) || d.category)}</span>
      </nav>
      <header class="k-article-header">
        <h1>${escapeHtml(d.title)}</h1>
        <div class="k-meta-line">
          <div class="k-meta-group">
            <span>${escapeHtml(ui.updatedAt)} <time datetime="${escapeHtml(d.updatedAt)}">${escapeHtml(d.updatedAt)}</time></span>
            <span aria-hidden="true">·</span>
            <span>${d.readingMinutes} ${escapeHtml(ui.readTimeUnit)}</span>
          </div>
          <a class="k-md-util" href="${escapeHtml(d.mdPath)}">${escapeHtml(ui.rawMarkdown)}</a>
        </div>
      </header>
      <div class="k-abstract">
        <p><strong class="k-abstract-lead">${escapeHtml(ui.directAnswerLabel)}</strong>${escapeHtml(d.directAnswer)}</p>
      </div>
      ${tocList ? `<details class="k-toc-mobile"><summary>${escapeHtml(ui.tocTitle)}</summary>${tocList}</details>` : ''}
      <div class="k-prose">
        ${d.htmlBody}
      </div>
      ${renderFaqSection(d.faq, ui)}
      <p class="k-footnote"><strong>${escapeHtml(ui.entityNoteTitle)}${locale === 'zh' ? '：' : ': '}</strong>${escapeHtml(l.disambiguation)}</p>
      ${pagerHtml}
      ${renderRelatedSection(d.related, allByUrl, fallbackRelated, ui)}
    </article>
  </main>
  <aside class="k-toc" aria-label="${escapeHtml(ui.tocTitle)}">
    ${tocList ? `<div class="k-toc-title">${escapeHtml(ui.tocTitle)}</div>${tocList}` : ''}
  </aside>
</div></div>`;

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
            { name: ui.navHome, url: `${config.origin}${localeHomePath(config, locale)}` },
            { name: ui.navDocs, url: `${config.origin}${l.docsPath}` },
            { name: d.title, url: d.canonicalUrl },
          ]),
        ];
        if (d.steps.length > 0) {
          graph.push({
            '@type': 'HowTo',
            name: d.title,
            description: d.description,
            step: d.steps.map((s, idx) => ({ '@type': 'HowToStep', position: idx + 1, name: s.name, text: s.text })),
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

        const pageTitle = locale === 'zh' ? `${d.seoTitle} | KIKO 文档` : `${d.seoTitle} | KIKO Docs`;
        const docRel = path.posix.join(l.prefix.replace(/^\//, ''), 'docs', d.slug, 'index.html');
        const mdRel = path.posix.join(l.prefix.replace(/^\//, ''), 'docs', `${d.slug}.md`);

        await writeFileEnsured(
          path.join(outDir, docRel),
          renderShell({
            config,
            locale,
            activeSection: 'docs',
            bodyClass: 'k-is-docs',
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
            showProgress: true,
            mainHtml: docMain,
            includeCtaBand: true,
            localeDocs: docs,
            localePosts: posts,
          })
        );
        await writeFileEnsured(path.join(outDir, mdRel), renderMarkdownMirror(config, d));
        written.push(docRel);
      }

      // 3. Blog Index — Editorial Magazine Front Page (Masthead -> Lead 16:9 -> Trio 3:2 -> Swiss Ledger)
      const featured = posts.find((p) => p.featured) || posts[0] || null;
      const nonFeatured = featured ? posts.filter((p) => p.slug !== featured.slug) : [];
      const illustratedTrio = nonFeatured.filter((p) => p.cover).slice(0, 3);
      const trioSlugs = new Set(illustratedTrio.map((p) => p.slug));
      const ledgerPosts = nonFeatured.filter((p) => !trioSlugs.has(p.slug));
      const activeCats = l.blogCategories.filter((c) => posts.some((p) => p.category === c.id));

      const tabsHtml =
        activeCats.length > 1
          ? `<div class="k-tabs" role="tablist" aria-label="Category filter">
          <button type="button" role="tab" class="k-tab is-active" data-k-filter-tab="all" aria-selected="true">${escapeHtml(ui.allCategories)}</button>
          ${activeCats
            .map(
              (c) =>
                `<button type="button" role="tab" class="k-tab" data-k-filter-tab="${escapeHtml(c.id)}" aria-selected="false">${escapeHtml(c.label)}</button>`
            )
            .join('\n          ')}
        </div>`
          : `<div class="k-tabs"><span class="k-tab is-active">${escapeHtml(ui.allCategories)}</span></div>`;

      const leadHtml = featured
        ? `<article class="k-lead-story k-reveal" data-k-item data-k-category="${escapeHtml(featured.category)}" data-k-haystack="${escapeHtml(`${featured.title} ${featured.description} ${featured.directAnswer} ${featured.tags.join(' ')}`)}">
      ${
        featured.cover
          ? `<a class="k-media-frame is-16x9" href="${escapeHtml(featured.urlPath)}">
        <img src="${escapeHtml(featured.cover)}" alt="${escapeHtml(featured.coverAlt || featured.title)}" width="1600" height="900" />
      </a>`
          : ''
      }
      <div class="k-lead-body">
        <div class="k-story-meta">
          <span class="k-meta-cat">${escapeHtml(blogCatLabel.get(featured.category) || featured.category)}</span>
          <span aria-hidden="true">·</span>
          <time datetime="${escapeHtml(featured.publishedAt)}">${escapeHtml(featured.publishedAt)}</time>
          <span aria-hidden="true">·</span>
          <span>${featured.readingMinutes} ${escapeHtml(ui.readTimeUnit)}</span>
        </div>
        <h2><a href="${escapeHtml(featured.urlPath)}">${escapeHtml(featured.title)}</a></h2>
        <p>${escapeHtml(featured.directAnswer)}</p>
        <div class="k-story-actions">
          <a class="k-read-link" href="${escapeHtml(featured.urlPath)}">${escapeHtml(ui.readMore)} <span class="k-arrow" aria-hidden="true">→</span></a>
          <a class="k-md-util" href="${escapeHtml(featured.mdPath)}">.md</a>
        </div>
      </div>
    </article>`
        : '';

      const trioHtml = illustratedTrio.length
        ? `<div class="k-story-trio" data-k-group>
      ${illustratedTrio
        .map(
          (p) => `<article class="k-story-card" data-k-item data-k-category="${escapeHtml(p.category)}" data-k-haystack="${escapeHtml(`${p.title} ${p.description} ${p.directAnswer} ${p.tags.join(' ')}`)}">
        <a class="k-media-frame is-3x2" href="${escapeHtml(p.urlPath)}">
          <img src="${escapeHtml(p.cover)}" alt="${escapeHtml(p.coverAlt || p.title)}" width="1200" height="800" loading="lazy" />
        </a>
        <div class="k-story-meta">
          <span class="k-meta-cat">${escapeHtml(blogCatLabel.get(p.category) || p.category)}</span>
          <span aria-hidden="true">·</span>
          <time datetime="${escapeHtml(p.publishedAt)}">${escapeHtml(p.publishedAt)}</time>
          <span aria-hidden="true">·</span>
          <span>${p.readingMinutes} ${escapeHtml(ui.readTimeUnit)}</span>
        </div>
        <h3><a href="${escapeHtml(p.urlPath)}">${escapeHtml(p.title)}</a></h3>
        <p>${escapeHtml(p.description)}</p>
      </article>`
        )
        .join('\n      ')}
    </div>`
        : '';

      const ledgerHtml = ledgerPosts.length
        ? `<section class="k-ledger-section" data-k-group aria-labelledby="k-ledger-title">
      <h2 id="k-ledger-title" class="k-ledger-heading">${escapeHtml(l.blogIndex.ledgerHeading)}</h2>
      <ul class="k-ledger-list">
        ${ledgerPosts
          .map(
            (p) => `<li class="k-ledger-row" data-k-item data-k-category="${escapeHtml(p.category)}" data-k-haystack="${escapeHtml(`${p.title} ${p.description} ${p.directAnswer} ${p.tags.join(' ')}`)}">
          <a href="${escapeHtml(p.urlPath)}">
            <time class="k-ledger-date" datetime="${escapeHtml(p.publishedAt)}">${escapeHtml(p.publishedAt)}</time>
            <span class="k-ledger-cat">${escapeHtml(blogCatLabel.get(p.category) || p.category)}</span>
            <span>
              <span class="k-ledger-title">${escapeHtml(p.title)}</span>
              <span class="k-ledger-excerpt">${escapeHtml(p.description)}</span>
            </span>
            <span class="k-ledger-time">${p.readingMinutes} ${escapeHtml(ui.readTimeUnit)} <span aria-hidden="true">→</span></span>
          </a>
        </li>`
          )
          .join('\n        ')}
      </ul>
    </section>`
        : '';

      const blogIndexMain = `<main id="main-content">
  <div class="k-wrap">
    <section class="k-masthead">
      <div class="k-masthead-top">
        <h1>${escapeHtml(l.blogIndex.h1)}</h1>
        <p class="k-masthead-desc">${escapeHtml(l.blogIndex.directAnswer)}</p>
      </div>
      <div class="k-masthead-bar">
        ${tabsHtml}
        <div class="k-masthead-tools">
          <div class="k-inline-search">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg>
            <input type="search" data-k-search placeholder="${escapeHtml(l.blogIndex.searchPlaceholder)}" aria-label="${escapeHtml(l.blogIndex.searchPlaceholder)}" />
          </div>
          <a class="k-rss-link" href="${escapeHtml(rssPath)}">${escapeHtml(ui.rssLabel)}</a>
          <a class="k-rss-link" href="${escapeHtml(l.blogPath)}index.md">.md</a>
        </div>
      </div>
    </section>
    ${leadHtml}
    ${trioHtml}
    ${ledgerHtml}
    <div class="k-empty" data-k-empty hidden>${escapeHtml(ui.noResults)}</div>
  </div>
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
            { name: ui.navHome, url: `${config.origin}${localeHomePath(config, locale)}` },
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
          bodyClass: 'k-is-blog',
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
          showProgress: false,
          mainHtml: blogIndexMain,
          includeCtaBand: true,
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

      // 4. Individual Blog Post — Long-Form Publication Reading Experience
      for (const p of posts) {
        const pair = p.translationKey ? translationMap.get(`blog:${p.translationKey}`) : null;
        const alternates = pair && pair.zh && pair.en ? { zh: pair.zh.urlPath, en: pair.en.urlPath } : null;
        const switchHref = pair?.[otherLocale]?.urlPath || config.locales[otherLocale].blogPath;
        const tocList = renderTocList(p.headings);
        const fallbackRelated = [...posts.filter((x) => x.slug !== p.slug).slice(0, 2), ...docs.slice(0, 2)];
        const catText = blogCatLabel.get(p.category) || p.category;
        const visualHtml = p.cover
          ? `<div class="k-post-cover-wrap"><figure style="margin:0;"><div class="k-media-frame is-16x9"><img src="${escapeHtml(p.cover)}" alt="${escapeHtml(p.coverAlt || p.title)}" width="1600" height="900" /></div></figure></div>`
          : p.diagram
            ? `<div class="k-post-cover-wrap">${renderBlogDiagram(p.diagram, locale)}</div>`
            : '';

        const postMain = `<main id="main-content">
  <article data-k-article>
    <header class="k-post-hero k-reveal">
      <nav class="k-breadcrumb" aria-label="Breadcrumb">
        <a href="${escapeHtml(localeHomePath(config, locale))}">${escapeHtml(ui.navHome)}</a>
        <span aria-hidden="true">/</span>
        <a href="${escapeHtml(l.blogPath)}">${escapeHtml(ui.navBlog)}</a>
        <span aria-hidden="true">/</span>
        <span class="k-meta-cat">${escapeHtml(catText)}</span>
      </nav>
      <h1>${escapeHtml(p.title)}</h1>
      <div class="k-meta-line">
        <div class="k-meta-group">
          <span>${escapeHtml(p.author)}</span>
          <span aria-hidden="true">·</span>
          <span>${escapeHtml(ui.publishedAt)} <time datetime="${escapeHtml(p.publishedAt)}">${escapeHtml(p.publishedAt)}</time></span>
          ${p.updatedAt !== p.publishedAt ? `<span aria-hidden="true">·</span><span>${escapeHtml(ui.updatedAt)} <time datetime="${escapeHtml(p.updatedAt)}">${escapeHtml(p.updatedAt)}</time></span>` : ''}
          <span aria-hidden="true">·</span>
          <span>${p.readingMinutes} ${escapeHtml(ui.readTimeUnit)}</span>
        </div>
        <a class="k-md-util" href="${escapeHtml(p.mdPath)}">${escapeHtml(ui.rawMarkdown)}</a>
      </div>
    </header>
    ${visualHtml}
    <div class="k-post-body-grid">
      <div style="min-width:0;">
        <div class="k-abstract">
          <p><strong class="k-abstract-lead">${escapeHtml(ui.directAnswerLabel)}</strong>${escapeHtml(p.directAnswer)}</p>
        </div>
        ${tocList ? `<details class="k-toc-mobile"><summary>${escapeHtml(ui.tocTitle)}</summary>${tocList}</details>` : ''}
        <div class="k-prose">
          ${p.htmlBody}
        </div>
        ${renderFaqSection(p.faq, ui)}
        <p class="k-footnote"><strong>${escapeHtml(ui.entityNoteTitle)}${locale === 'zh' ? '：' : ': '}</strong>${escapeHtml(l.disambiguation)}</p>
        ${renderRelatedSection(p.related, allByUrl, fallbackRelated, ui)}
      </div>
      <aside class="k-toc" aria-label="${escapeHtml(ui.tocTitle)}">
        ${tocList ? `<div class="k-toc-title">${escapeHtml(ui.tocTitle)}</div>${tocList}` : ''}
      </aside>
    </div>
  </article>
</main>`;

        const ogImg = p.cover ? `${config.origin}${p.cover}` : config.ogImage;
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
            articleSection: catText,
            keywords: p.keywords.length ? p.keywords.join(', ') : p.tags.join(', '),
            wordCount: p.wordCount,
            image: ogImg,
            author: { '@type': 'Organization', '@id': config.org.id, name: p.author },
            publisher: { '@id': config.org.id },
          },
          breadcrumbNode([
            { name: ui.navHome, url: `${config.origin}${localeHomePath(config, locale)}` },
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

        const pageTitle = locale === 'zh' ? `${p.seoTitle} | KIKO 博客` : `${p.seoTitle} | KIKO Blog`;
        const postRel = path.posix.join(l.prefix.replace(/^\//, ''), 'blog', p.slug, 'index.html');
        const mdRel = path.posix.join(l.prefix.replace(/^\//, ''), 'blog', `${p.slug}.md`);

        await writeFileEnsured(
          path.join(outDir, postRel),
          renderShell({
            config,
            locale,
            activeSection: 'blog',
            bodyClass: 'k-is-blog',
            pageTitle,
            description: p.description,
            keywords: p.keywords.length ? p.keywords : p.tags,
            canonicalUrl: p.canonicalUrl,
            mdAlternatePath: p.mdPath,
            rssPath,
            ogType: 'article',
            ogImageUrl: ogImg,
            publishedAt: p.publishedAt,
            updatedAt: p.updatedAt,
            alternates,
            switchHref,
            jsonLd: { '@context': 'https://schema.org', '@graph': graph },
            assetHash,
            showDocsMenu: false,
            showProgress: true,
            mainHtml: postMain,
            includeCtaBand: true,
            localeDocs: docs,
            localePosts: posts,
          })
        );
        await writeFileEnsured(path.join(outDir, mdRel), renderMarkdownMirror(config, p));
        written.push(postRel);
      }

      // 5. Public AI Employee Template Marketplace (/templates/ & /en/templates/)
      if (templateCatalog.templates.length > 0 && l.templatesPath && l.templatesIndex) {
        const ti = l.templatesIndex;
        const homePath = localeHomePath(config, locale);
        const loginHref = localeAuthHref(locale, 'login');
        const tplCatList = l.templateCategories || [];
        const tplCatLabel = new Map(tplCatList.map((c) => [c.id, c.label]));
        const industryOrder = Object.entries(l.templateIndustries || {});
        const activeTplIndustries = industryOrder.filter(([id]) => templateCatalog.templates.some((t) => t.industry === id));
        const tplTabsHtml =
          activeTplIndustries.length > 1
            ? `<div class="k-tabs" role="tablist" aria-label="Industry filter">
          <button type="button" role="tab" class="k-tab is-active" data-k-filter-tab="all" aria-selected="true">${escapeHtml(ui.allCategories)}</button>
          ${activeTplIndustries
            .map(
              ([id, label]) =>
                `<button type="button" role="tab" class="k-tab" data-k-filter-tab="${escapeHtml(id)}" aria-selected="false">${escapeHtml(label)}</button>`
            )
            .join('\n          ')}
        </div>`
            : `<div class="k-tabs"><span class="k-tab is-active">${escapeHtml(ui.allCategories)}</span></div>`;

        const cardsHtml = templateCatalog.templates
          .map((tpl) => {
            const copy = tpl[locale];
            const href = `${l.templatesPath}${tpl.key}/`;
            const cat = tplCatLabel.get(tpl.category) || tpl.category;
            const ind = l.templateIndustries?.[tpl.industry] || tpl.industry;
            const pkgCount = (copy.packages || []).length;
            const hay = `${copy.name} ${copy.role} ${copy.deliverables} ${copy.audience} ${(copy.tags || []).join(' ')} ${cat} ${ind}`;
            const avatarSrc = tpl.avatar ? `/employee-avatars/${encodeURIComponent(tpl.avatar)}.webp` : config.logoMark;
            return `<a class="k-tpl-card" href="${escapeHtml(href)}" data-k-item data-k-category="${escapeHtml(tpl.industry)}" data-k-haystack="${escapeHtml(hay)}">
        <div>
          <div class="k-tpl-card-head">
            <img class="k-tpl-avatar" src="${escapeHtml(avatarSrc)}" alt="${escapeHtml(copy.name)}" width="48" height="48" loading="lazy" />
            <div>
              <div class="k-tpl-card-cat">${escapeHtml(ind)} - ${escapeHtml(cat)}</div>
              <h2 class="k-tpl-card-title">${escapeHtml(copy.name)}</h2>
            </div>
          </div>
          <p class="k-tpl-card-role" style="margin-top:12px;">${escapeHtml(copy.role)}</p>
          ${copy.tags?.length ? `<div class="k-tpl-tags" style="margin-top:12px;">${copy.tags.map((tag) => `<span class="k-tpl-tag">${escapeHtml(tag)}</span>`).join('')}</div>` : ''}
        </div>
        <div class="k-tpl-card-foot">
          <span>${locale === 'zh' ? `${pkgCount} 个能力包` : `${pkgCount} ${pkgCount === 1 ? 'package' : 'packages'}`}</span>
          <span class="k-tpl-card-cta">${locale === 'zh' ? '查看详情' : 'View role'} <span aria-hidden="true">→</span></span>
        </div>
      </a>`;
          })
          .join('\n      ');

        const tplIndexMain = `<main id="main-content">
  <div class="k-wrap">
    <section class="k-masthead">
      <div class="k-masthead-top">
        <h1>${escapeHtml(ti.h1)}</h1>
        <p class="k-masthead-desc">${escapeHtml(ti.directAnswer)}</p>
      </div>
      <div class="k-masthead-bar">
        ${tplTabsHtml}
        <div class="k-masthead-tools">
          <div class="k-inline-search">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg>
            <input type="search" data-k-search placeholder="${escapeHtml(ti.searchPlaceholder)}" aria-label="${escapeHtml(ti.searchPlaceholder)}" />
          </div>
          <a class="k-rss-link" href="${escapeHtml(l.templatesPath)}index.md">.md</a>
        </div>
      </div>
    </section>
    <div class="k-tpl-grid" data-k-group>
      ${cardsHtml}
    </div>
    <div class="k-empty" data-k-empty hidden>${escapeHtml(ui.noResults)}</div>
  </div>
</main>`;

        const tplIndexSchema = {
          '@context': 'https://schema.org',
          '@graph': [
            ...orgGraphNodes(config, locale),
            {
              '@type': 'CollectionPage',
              name: ti.h1,
              description: ti.description,
              url: `${config.origin}${l.templatesPath}`,
              inLanguage: l.htmlLang,
              isPartOf: { '@id': config.brand.websiteId },
              mainEntity: {
                '@type': 'ItemList',
                itemListElement: templateCatalog.templates.map((tpl, idx) => ({
                  '@type': 'ListItem',
                  position: idx + 1,
                  name: tpl[locale].name,
                  description: tpl[locale].role,
                  url: `${config.origin}${l.templatesPath}${tpl.key}/`,
                })),
              },
            },
            breadcrumbNode([
              { name: ui.navHome, url: `${config.origin}${homePath}` },
              { name: ui.navTemplates, url: `${config.origin}${l.templatesPath}` },
            ]),
          ],
        };

        const tplIndexRel = path.posix.join(l.prefix.replace(/^\//, ''), 'templates', 'index.html');
        await writeFileEnsured(
          path.join(outDir, tplIndexRel),
          renderShell({
            config,
            locale,
            activeSection: 'templates',
            bodyClass: 'k-is-templates',
            pageTitle: ti.title,
            description: ti.description,
            keywords:
              locale === 'zh'
                ? ['AI员工模板', 'AI数字员工市场', 'KIKO模板', 'Skill能力包', 'MCP插件']
                : ['AI employee templates', 'AI digital worker marketplace', 'KIKO templates', 'MCP agents', 'open source'],
            canonicalUrl: `${config.origin}${l.templatesPath}`,
            mdAlternatePath: `${l.templatesPath}index.md`,
            rssPath,
            ogType: 'website',
            alternates: { zh: '/templates/', en: '/en/templates/' },
            switchHref: config.locales[otherLocale].templatesPath,
            jsonLd: tplIndexSchema,
            assetHash,
            showDocsMenu: false,
            showProgress: false,
            mainHtml: tplIndexMain,
            includeCtaBand: true,
            localeDocs: docs,
            localePosts: posts,
          })
        );
        await writeFileEnsured(
          path.join(outDir, l.prefix.replace(/^\//, ''), 'templates', 'index.md'),
          renderTemplateIndexMarkdownMirror(config, locale, templateCatalog)
        );
        written.push(tplIndexRel);

        for (const tpl of templateCatalog.templates) {
          const copy = tpl[locale];
          const urlPath = `${l.templatesPath}${tpl.key}/`;
          const mdPath = `${l.templatesPath}${tpl.key}.md`;
          const canonicalUrl = `${config.origin}${urlPath}`;
          const cat = tplCatLabel.get(tpl.category) || tpl.category;
          const ind = l.templateIndustries?.[tpl.industry] || tpl.industry;
          const avatarSrc = tpl.avatar ? `/employee-avatars/${encodeURIComponent(tpl.avatar)}.webp` : config.logoMark;

          const pkgsHtml = (copy.packages || [])
            .map((pkg) => {
              const isReq = pkg.onboarding === 'required';
              const skillItems = (pkg.skills || []).map((sk) => {
                const meta = templateCatalog.skills[sk];
                const name = meta ? (locale === 'zh' ? meta.name_zh : meta.name_en) : sk;
                const sum = meta ? (locale === 'zh' ? meta.summary_zh : meta.summary_en) : '';
                return `<li><strong>${escapeHtml(name)}</strong> <code>${escapeHtml(sk)}</code>${sum ? ` — ${escapeHtml(sum)}` : ''}</li>`;
              });
              const pluginItems = (pkg.plugins || []).map((pl) => {
                const meta = templateCatalog.plugins[pl];
                const name = meta ? (locale === 'zh' ? meta.name_zh : meta.name_en) : pl;
                const sum = meta ? (locale === 'zh' ? meta.summary_zh : meta.summary_en) : '';
                return `<li><strong>${escapeHtml(name)}</strong> <code>${escapeHtml(pl)}</code>${sum ? ` — ${escapeHtml(sum)}` : ''}</li>`;
              });
              return `<article class="k-tpl-pkg">
          <div class="k-tpl-pkg-head">
            <h3>${escapeHtml(pkg.name)}</h3>
            <span class="k-tpl-badge${isReq ? '' : ' is-optional'}">${escapeHtml(isReq ? ti.requiredBadge : ti.deferredBadge)}</span>
          </div>
          <p class="k-tpl-card-role">${escapeHtml(pkg.description)}</p>
          ${skillItems.length ? `<div style="margin-top:12px;font-size:0.78rem;font-weight:650;color:var(--ink-muted);">${escapeHtml(ti.skillsLabel)}</div><ul class="k-tpl-res-list">${skillItems.join('')}</ul>` : ''}
          ${pluginItems.length ? `<div style="margin-top:12px;font-size:0.78rem;font-weight:650;color:var(--ink-muted);">${escapeHtml(ti.pluginsLabel)}</div><ul class="k-tpl-res-list">${pluginItems.join('')}</ul>` : ''}
        </article>`;
            })
            .join('\n        ');

          const examplesHtml = (copy.examples || []).length
            ? `<section class="k-tpl-section">
        <h2>${escapeHtml(ti.examplesHeading)}</h2>
        <div class="k-tpl-example-list">
          ${copy.examples
            .map(
              (ex) => `<article class="k-tpl-example">
            <h3>${escapeHtml(ex.title)}</h3>
            <div class="k-tpl-example-grid">
              <div class="k-tpl-example-col"><strong>${escapeHtml(ti.examplePromptLabel)}</strong>${escapeHtml(ex.text)}</div>
              <div class="k-tpl-example-col"><strong>${escapeHtml(ti.exampleOutputLabel)}</strong>${escapeHtml(ex.output)}</div>
            </div>
          </article>`
            )
            .join('\n          ')}
        </div>
      </section>`
            : '';

          const othersHtml = templateCatalog.templates
            .filter((o) => o.key !== tpl.key)
            .slice(0, 3)
            .map(
              (o) => `<a class="k-related-item" href="${escapeHtml(`${l.templatesPath}${o.key}/`)}">
          <span class="k-related-kind">${escapeHtml(l.templateIndustries?.[o.industry] || o.industry)} - ${escapeHtml(tplCatLabel.get(o.category) || o.category)}</span>
          <span class="k-related-title">${escapeHtml(o[locale].name)}</span>
          <p class="k-related-desc">${escapeHtml(o[locale].role)}</p>
        </a>`
            )
            .join('\n        ');

          const detailMain = `<main id="main-content">
  <article class="k-tpl-detail k-reveal">
    <nav class="k-breadcrumb" aria-label="Breadcrumb">
      <a href="${escapeHtml(homePath)}">${escapeHtml(ui.navHome)}</a>
      <span aria-hidden="true">/</span>
      <a href="${escapeHtml(l.templatesPath)}">${escapeHtml(ui.navTemplates)}</a>
      <span aria-hidden="true">/</span>
      <span>${escapeHtml(ind)} - ${escapeHtml(cat)}</span>
    </nav>
    <header class="k-tpl-hero" style="margin-top:16px;">
      <div class="k-tpl-hero-main">
        <img class="k-tpl-avatar is-lg" src="${escapeHtml(avatarSrc)}" alt="${escapeHtml(copy.name)}" width="68" height="68" />
        <div>
          <div class="k-tpl-card-cat" style="margin-bottom:6px;">${escapeHtml(ind)} - ${escapeHtml(cat)}</div>
          <h1>${escapeHtml(copy.name)}</h1>
          <p class="k-tpl-card-role" style="font-size:var(--text-body);">${escapeHtml(copy.role)}</p>
          ${copy.tags?.length ? `<div class="k-tpl-tags" style="margin-top:12px;">${copy.tags.map((tag) => `<span class="k-tpl-tag">${escapeHtml(tag)}</span>`).join('')}</div>` : ''}
        </div>
      </div>
      <div class="k-tpl-hero-actions">
        <a class="k-md-util" href="${escapeHtml(mdPath)}">${escapeHtml(ui.rawMarkdown)}</a>
        <a class="k-btn-primary" href="${escapeHtml(loginHref)}">${escapeHtml(ti.useTemplate)}</a>
      </div>
    </header>
    <div class="k-tpl-meta-grid">
      <div class="k-tpl-meta-box"><div class="k-tpl-meta-label">${escapeHtml(ti.audienceLabel)}</div><div class="k-tpl-meta-val">${escapeHtml(copy.audience)}</div></div>
      <div class="k-tpl-meta-box"><div class="k-tpl-meta-label">${escapeHtml(ti.deliverablesLabel)}</div><div class="k-tpl-meta-val">${escapeHtml(copy.deliverables)}</div></div>
      <div class="k-tpl-meta-box"><div class="k-tpl-meta-label">${escapeHtml(ti.industryLabel)}</div><div class="k-tpl-meta-val">${escapeHtml(ind)}</div></div>
      <div class="k-tpl-meta-box"><div class="k-tpl-meta-label">${escapeHtml(ti.modelReqLabel)}</div><div class="k-tpl-meta-val">${escapeHtml(copy.model_requirements)}</div></div>
    </div>
    <section class="k-tpl-section">
      <h2>${escapeHtml(ti.packagesHeading)}</h2>
      <div class="k-tpl-pkg-list">
        ${pkgsHtml}
      </div>
    </section>
    ${examplesHtml}
    <p class="k-footnote"><strong>${escapeHtml(ui.entityNoteTitle)}${locale === 'zh' ? '：' : ': '}</strong>${escapeHtml(l.disambiguation)}</p>
    <section class="k-related" aria-labelledby="k-other-tpl-heading">
      <h2 id="k-other-tpl-heading">${escapeHtml(ti.otherTemplatesHeading)}</h2>
      <div class="k-related-grid">
        ${othersHtml}
      </div>
    </section>
  </article>
</main>`;

          const detailSchema = {
            '@context': 'https://schema.org',
            '@graph': [
              ...orgGraphNodes(config, locale),
              {
                '@type': 'SoftwareApplication',
                name: `${copy.name} — KIKO AI Employee Template`,
                description: copy.role,
                url: canonicalUrl,
                applicationCategory: 'BusinessApplication',
                applicationSubCategory: cat,
                operatingSystem: 'Web',
                inLanguage: l.htmlLang,
                keywords: (copy.tags || []).join(', '),
                isPartOf: { '@id': config.brand.softwareId },
                publisher: { '@id': config.org.id },
              },
              breadcrumbNode([
                { name: ui.navHome, url: `${config.origin}${homePath}` },
                { name: ui.navTemplates, url: `${config.origin}${l.templatesPath}` },
                { name: copy.name, url: canonicalUrl },
              ]),
            ],
          };

          const detailTitle =
            locale === 'zh'
              ? `${copy.name} · AI 员工模板 | KIKO（kikoteam.com）`
              : `${copy.name} · AI Employee Template | KIKO (kikoteam.com)`;
          const detailRel = path.posix.join(l.prefix.replace(/^\//, ''), 'templates', tpl.key, 'index.html');
          const detailMdRel = path.posix.join(l.prefix.replace(/^\//, ''), 'templates', `${tpl.key}.md`);

          await writeFileEnsured(
            path.join(outDir, detailRel),
            renderShell({
              config,
              locale,
              activeSection: 'templates',
              bodyClass: 'k-is-templates',
              pageTitle: detailTitle,
              description: `${copy.name}: ${copy.role} (${copy.deliverables})`,
              keywords: [...(copy.tags || []), copy.name, 'KIKO', 'Kikoteam'],
              canonicalUrl,
              mdAlternatePath: mdPath,
              rssPath,
              ogType: 'website',
              alternates: {
                zh: `/templates/${tpl.key}/`,
                en: `/en/templates/${tpl.key}/`,
              },
              switchHref: `${config.locales[otherLocale].templatesPath}${tpl.key}/`,
              jsonLd: detailSchema,
              assetHash,
              showDocsMenu: false,
              showProgress: false,
              mainHtml: detailMain,
              includeCtaBand: true,
              localeDocs: docs,
              localePosts: posts,
            })
          );
          await writeFileEnsured(
            path.join(outDir, detailMdRel),
            renderTemplateMarkdownMirror(config, locale, tpl, templateCatalog)
          );
          written.push(detailRel);
        }
      }
    }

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
      templates: templateCatalog.templates.length,
      hasZhLanding,
      hasEnLanding,
      hasZhAngel,
      hasEnAngel,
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
