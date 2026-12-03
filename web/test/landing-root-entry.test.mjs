import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import { Window } from 'happy-dom';
import { parse, compileScript } from '@vue/compiler-sfc';
import esbuild from 'esbuild';

const window = new Window({ url: 'https://kikoteam.com/register' });
for (const name of [
  'window', 'document', 'navigator', 'location', 'history', 'HTMLElement', 'Element', 'SVGElement',
  'ShadowRoot', 'Node', 'Text', 'Comment', 'Image', 'InputEvent', 'MouseEvent', 'KeyboardEvent',
  'HTMLInputElement', 'Document', 'MutationObserver', 'ResizeObserver', 'getComputedStyle',
  'requestAnimationFrame', 'cancelAnimationFrame', 'matchMedia',
]) {
  if (name === 'window') globalThis.window = window;
  else if (window[name] !== undefined) {
    Object.defineProperty(globalThis, name, {
      configurable: true,
      writable: true,
      value: typeof window[name] === 'function' && ['getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame', 'matchMedia'].includes(name)
        ? window[name].bind(window)
        : window[name],
    });
  }
}

const built = await esbuild.build({
  stdin: {
    contents: `export { default as Direction2App } from './src/direction2/Direction2App.vue';
      export { createApp, h, nextTick } from 'vue';`,
    resolveDir: process.cwd(),
    loader: 'ts',
  },
  bundle: true,
  write: false,
  format: 'esm',
  platform: 'node',
  define: { 'import.meta.env.VITE_PLATFORM_REAL': 'true', 'import.meta.env.DEV': 'false' },
  plugins: [{
    name: 'vue-test',
    setup(build) {
      build.onLoad({ filter: /\.vue$/ }, async ({ path }) => {
        const { descriptor } = parse(await fs.readFile(path, 'utf8'));
        return { contents: compileScript(descriptor, { id: path, inlineTemplate: true }).content, loader: 'ts' };
      });
    },
  }],
});

const { Direction2App, createApp, h, nextTick } =
  await import(`data:text/javascript;base64,${Buffer.from(built.outputFiles[0].text).toString('base64')}`);
const wait = async () => { await nextTick(); await new Promise(r => setTimeout(r, 50)); await nextTick(); };

test('/register opens AuthView on the register tab when unauthenticated', async () => {
  window.history.replaceState(null, '', '/register');
  globalThis.fetch = async url => {
    if (url.endsWith('/me')) return Response.json({ error: { code: 'unauthenticated', message: 'unauthenticated' } }, { status: 401 });
    if (url.endsWith('/auth/options')) return Response.json({ password_registration_enabled: true, email_code_enabled: false, registration_verification_required: false });
    throw new Error('Unexpected fetch: ' + url);
  };
  const host = document.createElement('div');
  document.body.appendChild(host);
  const app = createApp({ render: () => h(Direction2App) });
  app.mount(host);
  try {
    await wait();
    assert.match(host.textContent, /设置密码/);
    assert.match(host.textContent, /创建账号/);
  } finally {
    app.unmount();
    host.remove();
    await wait();
  }
});

test('/login enters workspace and normalizes URL back to / when already signed in', async () => {
  window.history.replaceState(null, '', '/login');
  globalThis.fetch = async url => {
    if (url.endsWith('/me')) {
      return Response.json({
        user: { id: 'u1', name: 'Admin', email: 'admin@example.test', is_platform_admin: true, email_verified: true },
        workspaces: [{ id: 'ws1', name: 'Main Space', description: '', role: 'owner', version: 1 }],
      });
    }
    if (url.includes('/workspaces?')) {
      return Response.json({ items: [{ id: 'ws1', name: 'Main Space', description: '', role: 'owner', version: 1 }], total: 1, page: 1, page_size: 50 });
    }
    if (url.includes('/agent-templates') || url.includes('/official-agent-templates')) {
      return Response.json({ items: [], total: 0 });
    }
    if (url.includes('/assistant')) return Response.json({ pending: false });
    if (url.includes('/human-requests/summary')) return Response.json({ pending_count: 0 });
    if (url.includes('/referral-settings')) return Response.json({ enabled: false, version: 0 });
    return Response.json({ items: [], total: 0 });
  };
  const host = document.createElement('div');
  document.body.appendChild(host);
  const app = createApp({ render: () => h(Direction2App) });
  app.mount(host);
  try {
    await wait();
    assert.equal(window.location.pathname, '/');
    assert.match(host.textContent, /Main Space/);
  } finally {
    app.unmount();
    host.remove();
    await wait();
  }
});
