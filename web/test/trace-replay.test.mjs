import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import { Window } from 'happy-dom';
import { parse, compileScript } from '@vue/compiler-sfc';
import esbuild from 'esbuild';

const window = new Window({ url: 'http://127.0.0.1:5173/' });
globalThis.window = window;
for (const name of ['document', 'navigator', 'HTMLElement', 'Element', 'SVGElement', 'Node', 'Text', 'Comment', 'Image', 'InputEvent', 'MouseEvent', 'KeyboardEvent', 'HTMLInputElement', 'Document', 'MutationObserver', 'ResizeObserver']) {
  if (window[name] !== undefined) Object.defineProperty(globalThis, name, { configurable: true, writable: true, value: window[name] });
}
for (const name of ['getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame']) globalThis[name] = window[name].bind(window);
const bundle = await esbuild.build({
  stdin: { contents: "export {default as View} from './src/direction2/views/PlatformTraceReplay.vue'; export {traceLocation} from './src/direction2/api/trace-replay'; export {createApp,h,nextTick,ref} from 'vue';", resolveDir: process.cwd(), loader: 'ts' },
  bundle: true, write: false, format: 'esm', platform: 'node',
  define: { 'import.meta.env.VITE_PLATFORM_REAL': 'true', 'import.meta.env.DEV': 'false' },
  plugins: [{ name: 'vue', setup(build) {
    build.onLoad({ filter: /\.vue$/ }, async ({ path }) => {
      const { descriptor } = parse(await fs.readFile(path, 'utf8'));
      return { contents: compileScript(descriptor, { id: path, inlineTemplate: true }).content, loader: 'ts' };
    });
  } }],
});
const { View, traceLocation, createApp, h, nextTick, ref } = await import(`data:text/javascript;base64,${Buffer.from(bundle.outputFiles[0].text).toString('base64')}`);
const settle = async () => { await new Promise(resolve => setTimeout(resolve, 30)); await nextTick(); };
const workspace = 'work';
const conv = 'e6cd4c11-f1a7-404d-b377-155f3abf915f';
const sessions = [
  { id: 'chat', mode: 'chat', title: '', created_at: '' },
  { id: 'task-session', mode: 'task', title: '执行查询', task_id: 'task', created_at: '' },
];
const entry = (id, role, parts) => ({ id, at: '', role, parts });

test('Trace deep links select a source and replay paginated tool calls without interpreting HTML', async () => {
  const calls = [];
  globalThis.fetch = async url => {
    const u = new URL(url, window.location.href);
    calls.push(Object.fromEntries(u.searchParams));
    if (u.searchParams.get('kind') === 'trigger') return Response.json({ sessions: [sessions[1]], session: sessions[1], history: { state: 'ambiguous' } });
    if (u.searchParams.get('session') === 'task-session') return Response.json({ sessions: [sessions[1]], session: sessions[1], history: { state: 'ready', entries: [entry('three', 'assistant', [{ kind: 'text', text: '任务结果' }])] } });
    if (u.searchParams.get('offset')) return Response.json({ sessions: [sessions[0]], session: sessions[0], history: { state: 'ready', entries: [entry('two', 'toolResult', [{ kind: 'text', tool: 'lookup', text: 'tool result' }])] } });
    return Response.json({ sessions, session: sessions[0], history: { state: 'ready', next_offset: 72, entries: [entry('one', 'assistant', [{ kind: 'tool', tool: 'lookup', arguments: '<script>plain trace text</script>' }])] } });
  };
  const target = ref('conversation:' + conv);
  const parent = document.createElement('div');
  document.body.appendChild(parent);
  const app = createApp({ setup: () => () => h(View, { workspace, target: target.value }) });
  const click = label => [...parent.querySelectorAll('button')].find(button => button.textContent.trim() === label).click();
  try {
    app.mount(parent);
    await settle();
    const link = new URL(traceLocation(workspace, 'conversation', conv), window.location.href);
    assert.deepEqual(Object.fromEntries(new URLSearchParams(link.hash.split('?')[1])), { ws: workspace, view: 'tasks', sub: 'trace', trace: target.value });
    assert.deepEqual(calls[0], { kind: 'conversation', id: conv });
    assert.match(parent.textContent, /plain trace text/);
    assert.equal(parent.querySelector('script'), null);
    click('加载更多');
    await settle();
    assert.deepEqual(calls[1], { kind: 'conversation', id: conv, session: 'chat', offset: '72' });
    assert.match(parent.textContent, /tool result/);
    click('执行查询');
    await settle();
    assert.match(parent.textContent, /任务结果/);
    assert.doesNotMatch(parent.textContent, /tool result/);
    target.value = 'trigger:' + conv;
    await settle();
    assert.match(parent.textContent, /不能与其他运行安全分开/);
    assert.doesNotMatch(parent.textContent, /任务结果/);
  } finally {
    app.unmount();
    parent.remove();
  }
});
