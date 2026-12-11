import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { Window } from 'happy-dom';
import { parse, compileScript } from '@vue/compiler-sfc';
import esbuild from 'esbuild';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const webRoot = path.resolve(__dirname, '..');

const win = new Window({ url: 'http://127.0.0.1:5173/' });
for (const name of [
  'Event', 'EventTarget', 'PointerEvent', 'location', 'history', 'window', 'document', 'navigator',
  'localStorage', 'HTMLElement', 'Element', 'SVGElement', 'Node', 'Text', 'Comment', 'Image',
  'InputEvent', 'MouseEvent', 'KeyboardEvent', 'HTMLInputElement', 'HTMLSelectElement',
  'Document', 'MutationObserver', 'ResizeObserver', 'getComputedStyle',
  'requestAnimationFrame', 'cancelAnimationFrame',
]) {
  if (name === 'window') {
    globalThis.window = win;
  } else if (win[name] !== undefined) {
    Object.defineProperty(globalThis, name, {
      configurable: true,
      writable: true,
      value:
        typeof win[name] === 'function' &&
        ['getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame'].includes(name)
          ? win[name].bind(win)
          : win[name],
    });
  }
}

const built = await esbuild.build({
  stdin: {
    contents: `
      export * from './src/direction2/i18n/index.ts';
      export { naiveLocale, naiveDateLocale } from './src/direction2/i18n/naive.ts';
      export { localizedTemplateContent, localizedTemplateTag, resolveTemplateLocaleCopy } from './src/direction2/api/template-display.ts';
      export { renderInstruction } from './src/direction2/api/templates.ts';
      export { categories, resourceHighlights, resourceSummary, pluginConnectionLabel } from './src/direction2/api/resource-display.ts';
      export { default as LanguageSwitcher } from './src/direction2/components/LanguageSwitcher.vue';
      export { default as AuthView } from './src/direction2/views/AuthView.vue';
      export { default as InvitationView } from './src/direction2/views/InvitationView.vue';
      export { createApp, h, nextTick } from 'vue';
      export { NMessageProvider, NDialogProvider, zhCN, enUS } from 'naive-ui';
    `,
    resolveDir: webRoot,
    loader: 'ts',
  },
  bundle: true,
  write: false,
  format: 'esm',
  platform: 'node',
  define: {
    'import.meta.env.VITE_PLATFORM_REAL': 'true',
    'import.meta.env.DEV': 'false',
  },
  plugins: [
    {
      name: 'vue-test',
      setup(build) {
        build.onLoad({ filter: /\.vue$/ }, async ({ path: filePath }) => {
          const source = await fs.readFile(filePath, 'utf8');
          const { descriptor } = parse(source);
          return {
            contents: compileScript(descriptor, { id: filePath, inlineTemplate: true }).content,
            loader: 'ts',
          };
        });
      },
    },
  ],
});

const mod = await import(
  `data:text/javascript;base64,${Buffer.from(built.outputFiles[0].text, 'utf8').toString('base64')}`
);

const {
  DEFAULT_LOCALE,
  LOCALE_STORAGE_KEY,
  currentLocale,
  availableLocales,
  isZh,
  isEn,
  summaryLanguage,
  naiveLocale,
  naiveDateLocale,
  initLocale,
  setLocale,
  toggleLocale,
  normalizeLocale,
  registerLocale,
  getMessagesForLocale,
  t,
  formatDate,
  formatDateTime,
  formatNumber,
  compareLocaleText,
  listSeparator,
  landingUrl,
  docsUrl,
  blogUrl,
  templatesUrl,
  withLangQuery,
  localizedTemplateContent,
  localizedTemplateTag,
  resolveTemplateLocaleCopy,
  renderInstruction,
  categories,
  resourceHighlights,
  resourceSummary,
  pluginConnectionLabel,
  LanguageSwitcher,
  AuthView,
  InvitationView,
  createApp,
  h,
  nextTick,
  NMessageProvider,
  NDialogProvider,
  zhCN,
  enUS,
} = mod;

function resetLocaleState(url = 'http://127.0.0.1:5173/') {
  win.localStorage.clear();
  win.happyDOM.setURL(url);
  setLocale(DEFAULT_LOCALE, { persist: false });
}

test('i18n dictionaries maintain 100% key, placeholder, and non-CJK parity across all 11 namespaces', () => {
  const zh = getMessagesForLocale('zh-CN');
  const en = getMessagesForLocale('en-US');
  const zhKeys = Object.keys(zh).sort();
  const enKeys = Object.keys(en).sort();

  assert.ok(zhKeys.length >= 4000, `expected >= 4000 total i18n keys, got ${zhKeys.length}`);
  assert.deepEqual(enKeys, zhKeys, 'en-US and zh-CN key sets must match identically');

  const placeholderRe = /\{([a-zA-Z0-9_]+)\}/g;
  const hanRe = /[\u4e00-\u9fff]/;
  const allowedEnHanKeys = new Set(['common.lang.zh']);

  for (const key of zhKeys) {
    assert.equal(typeof zh[key], 'string', `zh-CN[${key}] must be string`);
    assert.equal(typeof en[key], 'string', `en-US[${key}] must be string`);
    assert.ok(zh[key].length > 0, `zh-CN[${key}] must be non-empty`);
    assert.ok(en[key].length > 0, `en-US[${key}] must be non-empty`);

    const zhParams = [...zh[key].matchAll(placeholderRe)].map((m) => m[1]).sort();
    const enParams = [...en[key].matchAll(placeholderRe)].map((m) => m[1]).sort();
    assert.deepEqual(enParams, zhParams, `placeholder mismatch on key "${key}": zh=${zhParams} en=${enParams}`);

    if (!allowedEnHanKeys.has(key)) {
      assert.equal(hanRe.test(en[key]), false, `unexpected Han character in en-US[${key}]: ${en[key]}`);
    }
  }
});

test('production web/src files contain no unintended hardcoded Chinese UI text', async () => {
  const srcRoot = path.join(webRoot, 'src');
  const blockCommentRe = /\/\*[\s\S]*?\*\/|<!--[\s\S]*?-->/g;
  const lineCommentRe = /(?<!:)\/\/.*$/;
  const hanRe = /[\u4e00-\u9fff]/;

  const allowedLineSnippets = new Map([
    ['direction2/Direction2App.vue', ['所有者', '管理员', '成员']],
    ['direction2/i18n/index.ts', ["shortLabel: '中'", "label: '简体中文'"]],
    ['direction2/i18n/locales/en-US/common.ts', ["'lang.zh': '简体中文'"]],
    ['direction2/product-brand.ts', ["export const productDescriptor = '企业级AI员工云平台'"]],
    ['direction2/views/HomeDashboard.vue', ["err.message === '接口不存在'"]],
  ]);

  const violations = [];
  async function walk(dir) {
    for (const entry of await fs.readdir(dir, { withFileTypes: true })) {
      const full = path.join(dir, entry.name);
      if (entry.isDirectory()) {
        await walk(full);
        continue;
      }
      if (!/\.(vue|ts|js)$/.test(entry.name)) continue;
      const rel = path.relative(srcRoot, full).split(path.sep).join('/');
      if (rel.startsWith('direction2/mock-server/') || rel.startsWith('direction2/i18n/locales/zh-CN/')) continue;

      const text = await fs.readFile(full, 'utf8');
      const stripped = text.replace(blockCommentRe, (m) => '\n'.repeat((m.match(/\n/g) || []).length));
      const allowed = allowedLineSnippets.get(rel) || [];
      stripped.split('\n').forEach((line, idx) => {
        const code = line.replace(lineCommentRe, '');
        if (!hanRe.test(code)) return;
        if (allowed.some((snippet) => code.includes(snippet))) return;
        violations.push(`${rel}:${idx + 1}: ${code.trim().slice(0, 120)}`);
      });
    }
  }
  await walk(srcRoot);
  assert.deepEqual(violations, [], `Found unintended hardcoded Chinese UI text:\n${violations.join('\n')}`);
});

test('i18n core resolves URL ?lang=, hash #/?lang=, localStorage, interpolation, URLs, and Naive UI locales', () => {
  resetLocaleState('http://127.0.0.1:5173/');
  assert.equal(initLocale(), 'zh-CN');
  assert.equal(isZh.value, true);
  assert.equal(isEn.value, false);
  assert.equal(summaryLanguage.value, 'zh');
  assert.equal(document.documentElement.lang, 'zh-CN');
  assert.equal(naiveLocale.value, zhCN);
  assert.equal(listSeparator(), '、');
  assert.equal(landingUrl(), '/');
  assert.equal(docsUrl('quickstart/'), '/docs/quickstart/');
  assert.equal(blogUrl(), '/blog/');
  assert.equal(templatesUrl('business-analyst/'), '/templates/business-analyst/');

  // Query param ?lang=en overrides default and persists to localStorage.
  resetLocaleState('http://127.0.0.1:5173/login?lang=en');
  assert.equal(initLocale(), 'en-US');
  assert.equal(win.localStorage.getItem(LOCALE_STORAGE_KEY), 'en-US');
  assert.equal(isEn.value, true);
  assert.equal(summaryLanguage.value, 'en');
  assert.equal(document.documentElement.lang, 'en');
  assert.equal(naiveLocale.value, enUS);
  assert.ok(naiveDateLocale.value);
  assert.equal(listSeparator(), ', ');
  assert.equal(landingUrl(), '/en/');
  assert.equal(docsUrl('quickstart/'), '/en/docs/quickstart/');
  assert.equal(blogUrl(), '/en/blog/');
  assert.equal(templatesUrl('business-analyst/'), '/en/templates/business-analyst/');
  assert.equal(withLangQuery('/login'), '/login?lang=en');
  assert.equal(withLangQuery('/login?next=1#top', 'zh-CN'), '/login?next=1&lang=zh#top');

  // Hash query #/?lang=zh overrides stored en-US.
  win.happyDOM.setURL('http://127.0.0.1:5173/#/?view=market&lang=zh');
  assert.equal(initLocale(), 'zh-CN');
  assert.equal(win.localStorage.getItem(LOCALE_STORAGE_KEY), 'zh-CN');

  // Persisted value survives reload without ?lang=.
  setLocale('en-US', { persist: true });
  win.happyDOM.setURL('http://127.0.0.1:5173/');
  assert.equal(initLocale(), 'en-US');

  // Normalization covers variant forms.
  assert.equal(normalizeLocale('en_GB'), 'en-US');
  assert.equal(normalizeLocale('zh-Hans'), 'zh-CN');
  assert.equal(normalizeLocale(''), null);

  // Single-pass interpolation guards against double-interpolation and preserves missing placeholders.
  assert.equal(
    t('common.pagination.summary', { page: '{total}', totalPages: 4, total: 80 }),
    'Page {total} / 4 · 80 total',
  );
  assert.equal(t('common.unit.days', {}), '{count} days');

  // Formatting & localeCompare helpers work cleanly in both locales.
  assert.ok(formatDate('2026-12-08T12:00:00Z').length > 0);
  assert.ok(formatDateTime('2026-12-08T12:00:00Z').length > 0);
  assert.equal(formatDate('not-a-date', undefined, '--'), '--');
  assert.equal(formatNumber(12345), '12,345');
  assert.equal(compareLocaleText('alpha', 'beta') < 0, true);

  // toggleLocale flips back to zh-CN.
  assert.equal(toggleLocale(), 'zh-CN');
  assert.equal(currentLocale.value, 'zh-CN');
});

test('template-display and resource-display overlay official English metadata without mutating raw content', () => {
  resetLocaleState();
  const tpl = {
    builtin_key: 'business-analyst',
    id: 'tpl-1',
    scope: 'official',
    version: 1,
    sequence: 1,
    template_version_id: 'tv-1',
    latest_version_id: 'tv-1',
    published_version_id: 'tv-1',
    has_unpublished_changes: false,
    is_listed: true,
    recommended_rank: 60,
    status: 'published',
    published_at: '2026-12-01T00:00:00Z',
    content: {
      schema_version: 1,
      name: '经营数据分析师',
      avatar: 'cn-v2-01',
      role: 'excel 汇总与对账',
      category: 'analytics',
      industry: 'retail',
      tags: ['数据分析', 'Excel'],
      audience: '经营负责人',
      deliverables: '指标汇总',
      model_requirements: '需启用已验证模型',
      instruction_template: '按{{preference}}计算',
      parameters: [{ key: 'preference', label: '统计口径', description: '', type: 'short_text', required: false, default: '销售额' }],
      packages: [{ package_key: 'core', name: '基础交付', description: '核心能力', onboarding_requirement: 'required', skills: [], plugins: [] }],
      resource_refs: [],
      examples: [{ key: 'first_task', title: '首次试用', text: '示例输入', output: '示例输出', package_keys: ['core'] }],
    },
    card: {
      locales: {
        en: {
          name: 'Business Data Analyst',
          role: 'Consolidate Excel workbooks and reconcile records.',
          tags: ['Data Analysis', 'Excel'],
          audience: 'Operations leads',
          deliverables: 'Metric summary',
          model_requirements: 'Requires a verified model',
          instruction_template: 'Calculate by {{preference}}',
          parameters: { preference: { label: 'Metric basis', default: 'Revenue' } },
          packages: { core: { name: 'Core Delivery', description: 'Core skills' } },
          examples: { first_task: { title: 'First Try', text: 'Sample prompt', output: 'Sample output' } },
        },
      },
    },
  };

  assert.equal(resolveTemplateLocaleCopy(tpl, 'zh-CN'), null);
  assert.equal(localizedTemplateContent(tpl, 'zh-CN').name, '经营数据分析师');
  assert.equal(renderInstruction(tpl.content, { preference: ['A', 'B'] }), '按A、B计算');

  setLocale('en-US', { persist: false });
  const enContent = localizedTemplateContent(tpl, 'en-US');
  assert.equal(enContent.name, 'Business Data Analyst');
  assert.equal(enContent.packages[0].name, 'Core Delivery');
  assert.equal(enContent.parameters[0].label, 'Metric basis');
  assert.equal(enContent.examples[0].title, 'First Try');
  assert.equal(tpl.content.name, '经营数据分析师', 'raw template.content must not be mutated');
  assert.equal(localizedTemplateTag('数据分析', [tpl], 'en-US'), 'Data Analysis');
  assert.equal(localizedTemplateTag('开箱即用', [], 'en-US'), 'Ready to Use');
  assert.equal(localizedTemplateTag('人工审批', [], 'en-US'), 'Human Approval');
  assert.equal(renderInstruction(enContent, { preference: ['A', 'B'] }), 'Calculate by A, B');

  // Resource display helpers react to locale switches and highlights_en fallback.
  assert.equal(categories.dev, 'Engineering');
  const pluginItem = {
    description: 'fallback',
    auth_type: 'api_key',
    shared_connection_state: 'connected',
    card: { category: 'research', summary_zh: '中文简介', summary_en: 'English summary', highlights: '中文亮点', highlights_en: 'Web search, page extract' },
  };
  assert.equal(resourceSummary(pluginItem, 'en'), 'English summary');
  assert.equal(resourceHighlights(pluginItem, 'en'), 'Web search, page extract');
  assert.equal(resourceHighlights(pluginItem, 'zh'), '中文亮点');
  assert.equal(pluginConnectionLabel(pluginItem), 'Shared · Connected');
});

test('LanguageSwitcher, AuthView, and InvitationView update reactively between zh-CN and en-US', async () => {
  resetLocaleState('http://127.0.0.1:5173/login');
  globalThis.fetch = async (url) => {
    if (String(url).includes('/auth/options')) {
      return Response.json({
        password_login_enabled: true,
        password_registration_enabled: true,
        email_code_enabled: false,
        registration_requires_email_verification: false,
        initial_admin_setup: false,
      });
    }
    return Response.json({});
  };

  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp({
    render: () =>
      h(NMessageProvider, null, {
        default: () =>
          h(NDialogProvider, null, {
            default: () => h(AuthView, { onAuthenticated: () => {} }),
          }),
      }),
  });
  app.mount(host);
  await new Promise((r) => setTimeout(r, 30));
  await nextTick();

  assert.ok(host.textContent.includes('企业级AI员工云平台'));
  const enBtn = host.querySelector('button[data-locale="en-US"]');
  assert.ok(enBtn, 'AuthView must render LanguageSwitcher with en-US toggle');
  enBtn.click();
  await nextTick();

  assert.equal(currentLocale.value, 'en-US');
  assert.equal(document.documentElement.lang, 'en');
  assert.equal(win.localStorage.getItem(LOCALE_STORAGE_KEY), 'en-US');
  assert.ok(host.textContent.includes('Enterprise AI Employee Cloud Platform'));
  const docsLink = [...host.querySelectorAll('a')].find((a) => a.getAttribute('href') === '/en/docs/');
  assert.ok(docsLink, 'AuthView docs link must switch to /en/docs/ in en-US');
  app.unmount();
  host.remove();

  // InvitationView also renders in English and shows LanguageSwitcher.
  const invHost = document.createElement('div');
  document.body.append(invHost);
  const invApp = createApp({
    render: () =>
      h(InvitationView, {
        token: 'sample-token',
        user: null,
        invitation: {
          status: 'revoked',
          workspace_name: 'Acme',
          inviter_email: 'admin@example.com',
        },
        loading: false,
        error: '',
      }),
  });
  invApp.mount(invHost);
  await nextTick();
  assert.ok(invHost.querySelector('[data-testid="language-switcher"]'));
  assert.equal(/[\u4e00-\u9fff]/.test(invHost.textContent.replace('中', '')), false, `unexpected Chinese in EN InvitationView: ${invHost.textContent}`);
  invApp.unmount();
  invHost.remove();
});

test('registerLocale supports adding future languages with automatic en-US -> zh-CN fallback', async () => {
  resetLocaleState();
  registerLocale(
    {
      code: 'ja-JP',
      shortLabel: 'JA',
      label: '日本語',
      htmlLang: 'ja',
      intlLocale: 'ja-JP',
      summaryLang: 'en',
    },
    { 'common.action.save': '保存する' },
  );
  assert.ok(availableLocales.value.some((opt) => opt.code === 'ja-JP'));
  setLocale('ja-JP', { persist: false });
  assert.equal(document.documentElement.lang, 'ja');
  assert.equal(t('common.action.save'), '保存する');
  assert.equal(t('common.action.cancel'), 'Cancel', 'missing key in custom locale should fall back to en-US');

  // With > 2 registered locales, LanguageSwitcher automatically switches to a <select> menu.
  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp({ render: () => h(LanguageSwitcher) });
  app.mount(host);
  await nextTick();
  const select = host.querySelector('select.kiko-lang-select');
  assert.ok(select, 'LanguageSwitcher should render <select> when >2 locales are registered');
  assert.equal(select.value, 'ja-JP');
  app.unmount();
  host.remove();
  setLocale('zh-CN', { persist: false });
});
