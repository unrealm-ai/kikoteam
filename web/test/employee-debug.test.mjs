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
  stdin: { contents: "export {default as View} from './src/direction2/components/workforce/WorkforceDebugTab.vue'; export {createApp,nextTick} from 'vue';", resolveDir: process.cwd(), loader: 'ts' },
  bundle: true, write: false, format: 'esm', platform: 'node',
  define: { 'import.meta.env.VITE_PLATFORM_REAL': 'true', 'import.meta.env.DEV': 'false' },
  plugins: [{ name: 'vue', setup(build) {
    build.onLoad({ filter: /\.vue$/ }, async ({ path }) => {
      if (path.endsWith('/TaskDetailPanel.vue')) return { contents:"export default {render() {return null}}", loader: 'js' };
      const { descriptor } = parse(await fs.readFile(path, 'utf8'));
      return { contents: compileScript(descriptor, { id: path, inlineTemplate: true }).content, loader: 'ts' };
    });
  } }],
});
const { View, createApp, nextTick } = await import(`data:text/javascript;base64,${Buffer.from(bundle.outputFiles[0].text).toString('base64')}`);
const settle = async () => { await new Promise(resolve => setTimeout(resolve, 45)); await nextTick(); };

test('Employee debug submits raw instructions and an explicit empty selection, then opens its Trace', async () => {
  let posted;
  const task = {task_id:'e6cd4c11-f1a7-404d-b377-155f3abf915f', session_id:'session', submitted_by:'actor', submitter_name:'维护人', status:'queued', package_ids:[], created_at:'2026-01-01T00:00:00Z'};
  globalThis.fetch = async (url, init = {}) => {
    const path = new URL(url, window.location.href).pathname;
    if (path.endsWith('/capability-packages')) return Response.json({page:1,total:0,items:[]});
    if (path.endsWith('/trace-replay')) return Response.json({sessions:[],history:{state:'missing'}});
    assert.match(path, /\/agents\/employee\/debug-tasks$/);
    if (init.method === 'POST') { posted = JSON.parse(init.body); return Response.json(task); }
    return Response.json({items:posted ? [task] : [],next_cursor:null});
  };
  const parent = document.createElement('div');
  document.body.appendChild(parent);
  const app = createApp(View, {workspace:'workspace',employee:'employee',enabled:true});
  const button = label => [...document.body.querySelectorAll('button')].find(b => b.textContent.trim() === label);
  try {
    app.mount(parent);
    await settle();
    button('新建测试任务').click();
    await settle();
    const input = document.body.querySelector('textarea');
    assert.ok(input);
    input.value = '  保留原始输入  ';
    input.dispatchEvent(new window.InputEvent('input', { bubbles:true }));
    await nextTick();
    assert.match(document.body.textContent, /真的发送消息或修改业务数据/);
    button('提交测试').click();
    await settle();
    assert.deepEqual(posted, {instruction:'  保留原始输入  ',package_ids:[]});
    assert.match(parent.textContent, /维护人/);
    button('Trace').click();
    await settle();
    assert.match(document.body.textContent, /测试 Trace/);
    assert.match(document.body.textContent, /没有已落盘的可用回放/);
  } finally {
    app.unmount();
    parent.remove();
  }
});
