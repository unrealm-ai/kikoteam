import assert from "node:assert/strict";
import test from "node:test";
import { createMcpToolName } from "@earendil-works/pi-mcp";
import { installPolicy } from "./capability-policy.mjs";

test("permission failures block calls and only actual results finish receipts", async () => {
  const handlers = new Map();
  const plugin = { plugin_id: "00000000-0000-4000-8000-000000000001", tools: [{ name: "lookup" }] };
  const name = createMcpToolName(`plugin_${plugin.plugin_id}`, "lookup");
  const forbidden = createMcpToolName(`plugin_${plugin.plugin_id}`, "delete");
  let active = [name, forbidden, "mcp__builtin__read"];
  const pi = {
    on: (type, handler) => handlers.set(type, handler),
    getAllTools: () => [{ name, parameters: { type: "object", properties: {} } }],
    getActiveTools: () => active,
    setActiveTools: (names) => { active = names; },
  };
  const requests = [];
  let available = true;
  let allowed = true;
  const request = async (_url, options) => {
    const body = JSON.parse(options.body);
    requests.push(body);
    assert.equal(options.headers.Authorization, "Bearer scoped-fixture");
    assert.equal(options.redirect, "error");
    if (!available) throw new Error("network unavailable");
    return { ok: true, json: async () => ({ allowed, call_id: "receipt" }) };
  };
  installPolicy(pi, { plugins: [plugin], url: "https://backend.test/guard", token: "scoped-fixture" }, request);
  await handlers.get("before_agent_start")();
  assert.deepEqual(active, [name, forbidden, "mcp__builtin__read"]); // Visibility is set at MCP registration.
  assert.equal((await handlers.get("tool_call")({ toolName: forbidden }, {})).block, true);
  assert.equal(requests.length, 0);
  available = false;
  const event = { toolName: name, toolCallId: "native-1", input: { private: "not sent to guard" } };
  assert.equal((await handlers.get("tool_call")(event, {})).block, true);
  available = true;
  allowed = false;
  assert.equal((await handlers.get("tool_call")(event, {})).block, true);
  await handlers.get("tool_result")(event);
  assert.equal(requests.length, 2);
  allowed = true;
  assert.equal(await handlers.get("tool_call")(event, {}), undefined);
  assert.equal(JSON.stringify(requests).includes("not sent to guard"), false);
  assert.equal(requests.at(-1).tool_name, "lookup");
  available = false;
  await handlers.get("tool_result")({ ...event, isError: false });
  assert.equal(requests.at(-1).phase, "finish");
  const count = requests.length;
  await handlers.get("tool_result")({ ...event, isError: false });
  assert.equal(requests.length, count); // No replay to repair a failed audit write.
  available = true;
  await handlers.get("tool_call")(event, {});
  const pending = requests.length;
  await handlers.get("tool_result")({ ...event, isError: true });
  assert.equal(requests.length, pending); // Transport error is an unknown remote outcome.
  await handlers.get("tool_call")(event, {});
  await handlers.get("tool_result")({ ...event, isError: true, details: { server: `plugin_${plugin.plugin_id}`, tool: "lookup" } });
  assert.equal(requests.at(-1).status, "failed"); // A real MCP business error is observable.
  assert.equal((await handlers.get("tool_call")({ toolName: "read_mcp_resource" }, {})).block, true);
});

test("fixed chat tools stay visible but old actor bindings cannot authorize a new input", async (t) => {
  const {mkdtempSync, writeFileSync, rmSync} = await import("node:fs");
  const {tmpdir} = await import("node:os");
  const {join} = await import("node:path");
  const dir = mkdtempSync(join(tmpdir(), "kiko-capability-"));
  const path = join(dir, "turn.json");
  const prior = process.env.KIKO_HUMAN_TOOLS_CONFIG;
  process.env.KIKO_HUMAN_TOOLS_CONFIG = path;
  t.after(() => {
    if (prior === undefined) delete process.env.KIKO_HUMAN_TOOLS_CONFIG;
    else process.env.KIKO_HUMAN_TOOLS_CONFIG = prior;
    rmSync(dir, {recursive:true, force:true});
  });
  const handlers = new Map(), tokens = [];
  const binding = {plugin_id:"fixture",tools:[{name:"lookup"}],relay:true};
  const tool = {name:createMcpToolName("plugin_fixture", "lookup"),parameters:{type:"object"}};
  const pi = {on:(key,fn)=>handlers.set(key,fn),getAllTools:()=>[tool]};
  installPolicy(pi, {turn_catalogue:true,url:"https://backend.test/guard"}, async (_url, opts) => {
    tokens.push(opts.headers.Authorization);
    return {ok:true,json:async()=>({allowed:true})};
  });
  const set = (cfg) => {
    writeFileSync(path, JSON.stringify(cfg), {mode:0o600});
    handlers.get("before_agent_start")();
  };
  const call = () => handlers.get("tool_call")({toolName:tool.name,toolCallId:"test"}, {});
  set({capability_token:"actor-one",turn_capability_plugins:[binding]});
  assert.equal(await call(), undefined);
  set({turn_capability_plugins:[]});
  assert.equal((await call()).block, true);
  assert.deepEqual(tokens, ["Bearer actor-one"]);
  set({capability_token:"actor-two",turn_capability_plugins:[binding]});
  assert.equal(await call(), undefined);
  assert.deepEqual(tokens, ["Bearer actor-one", "Bearer actor-two"]);
  assert.deepEqual(pi.getAllTools(), [tool]);
});

test("Manager relay skips the duplicate HTTP check but still requires the pinned model-facing schema", async () => {
  const handlers = new Map();
  const name = createMcpToolName("plugin_fixture", "lookup");
  let parameters = { properties: { q: { type: "string" } }, type: "object" };
  installPolicy({
    on: (event, handler) => handlers.set(event, handler),
    getAllTools: () => [{ name, parameters }],
  }, {
    token: "fixture",
    plugins: [{ plugin_id: "fixture", manager_enforced_relay: true, tools: [
      { name: "lookup", input_schema: { properties: { q: { type: "string" } } } },
    ] }],
  }, () => assert.fail("Manager relay must not issue duplicate authorization requests"));
  await handlers.get("before_agent_start")();
  assert.equal(await handlers.get("tool_call")({ toolName: name }, {}), undefined);
  parameters = { type: "object", properties: { q: { type: "number" } } };
  assert.equal((await handlers.get("tool_call")({ toolName: name }, {})).block, true);
  assert.equal((await handlers.get("tool_call")({ toolName: "list_mcp_resources" }, {})).block, true);
});
