import test from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import registerHumanTools, { refreshWorkMCP } from "./human-tools.mjs";

const listTool = "mcp__work_items__work_item_list_handoff_employees";
const currentTool = "mcp__work_items__work_item_get_current";
const config = (input = "first", role = "ordinary") => ({
  input, work_role: role, work_mcp_url: "https://example.test/mcp/work-items/" + role, work_mcp_token: "fixture-" + input,
});

function fixture(names = ["mcp__work_items__artifact_publish"]) {
  let active = [...names];
  const calls = [];
  const pi = {
    getActiveTools: () => active,
    getAllTools: () => names.map((name) => ({ name, exposure: active.includes(name) ? "direct" : "hidden" })),
    unregisterMcpServer: (name) => {
      calls.push({ operation: "unregister", name });
      setImmediate(() => { active = []; });
    },
    registerMcpServer: (name, next) => {
      assert.deepEqual(active, [], "old tools must be hidden before re-registering the same name");
      calls.push({ operation: "register", name, next });
      setImmediate(() => { active = [...names]; });
    },
  };
  return { pi, calls };
}

test("work MCP refresh waits out old definitions and registers only the next request headers", async () => {
  const { pi, calls } = fixture();
  await refreshWorkMCP(pi, config("first"), "ordinary");
  await refreshWorkMCP(pi, config("second"), "ordinary");
  assert.deepEqual(calls.map((c) => c.operation), ["unregister", "register", "unregister", "register"]);
  assert.ok(calls.every((c) => c.name === "work_items"));
  assert.deepEqual(calls[1].next.headers, { Authorization: "Bearer fixture-first", "X-Kiko-Work-Input": "first" });
  assert.deepEqual(calls[3].next.headers, { Authorization: "Bearer fixture-second", "X-Kiko-Work-Input": "second" });
  assert.equal(calls[3].next.exposure, "direct");
});

test("work MCP refresh does not admit a role mismatch or falsely accept unexpected exposed tools", async () => {
  const mismatched = fixture();
  await assert.rejects(refreshWorkMCP(mismatched.pi, config("next", "review"), "ordinary"), /kiko_work_mcp_unavailable/);
  assert.deepEqual(mismatched.calls, []);
  const unexpected = fixture([listTool, currentTool]);
  await assert.rejects(refreshWorkMCP(unexpected.pi, config(), "ordinary", AbortSignal.timeout(120)));
  assert.deepEqual(unexpected.calls.map((c) => c.operation), ["unregister", "register"]);
});

test("one task Pi rotates recipient, TaskSpace and plugin relay credentials", async (t) => {
  const dir = mkdtempSync(join(tmpdir(), "kiko-task-credentials-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const path = join(dir, "config.json");
  const prior = process.env.KIKO_HUMAN_TOOLS_CONFIG;
  process.env.KIKO_HUMAN_TOOLS_CONFIG = path;
  t.after(() => {
    if (prior === undefined) delete process.env.KIKO_HUMAN_TOOLS_CONFIG;
    else process.env.KIKO_HUMAN_TOOLS_CONFIG = prior;
  });
  const names = {
    human_confirmation: ["task_card_confirmation_list_candidates"],
    task_space_history: ["task_space_history_list_tasks", "task_space_history_get_task", "task_space_history_save_summary"],
    plugin_test: ["lookup"],
  };
  const hooks = new Map(), registrations = new Map();
  const active = () => [...registrations.keys()].flatMap((server) => names[server].map((tool) => "mcp__" + server + "__" + tool));
  const pi = {
    on: (name, handler) => hooks.set(name, handler), registerTool() {},
    unregisterMcpServer: (name) => registrations.delete(name),
    registerMcpServer: (name, config) => registrations.set(name, config),
    getActiveTools: active, getAllTools: () => active().map((name) => ({ name, exposure: "direct" })),
  };
  const write = (input, token) => writeFileSync(path, JSON.stringify({
    mode: "task", input, recipients_mcp: true, recipients_mcp_url: "https://manager.test/human",
    recipients_mcp_token: token, task_space_history_url: "https://manager.test/history", task_space_history_token: "history-" + input,
    relay_servers: { plugin_test: { url: "https://manager.test/relay", toolExposure: { lookup: "direct" } } },
    relay_headers: { plugin_test: { Authorization: "Bearer relay-" + input } },
  }), { mode: 0o600 });
  write("one", "human-one");
  registerHumanTools(pi);
  const start = hooks.get("before_agent_start");
  for (const input of ["one", "two"]) {
    write(input, "human-" + input);
    await start({}, { abort() { assert.fail("fresh credentials should be accepted"); } });
    assert.deepEqual(registrations.get("human_confirmation").headers, { Authorization: "Bearer human-" + input, "X-Kiko-Human-Input": input });
    assert.deepEqual(registrations.get("task_space_history").headers, { Authorization: "Bearer history-" + input, "X-Kiko-Task-Space-Input": input });
    assert.deepEqual(registrations.get("plugin_test"), {
      url: "https://manager.test/relay", headers: { Authorization: "Bearer relay-" + input }, exposure: "hidden", toolExposure: { lookup: "direct" },
    });
  }
  write("three", "");
  let aborted = false;
  await assert.rejects(start({}, { abort() { aborted = true; } }), /kiko_human_mcp_unavailable/);
  assert.ok(aborted);
  assert.equal(registrations.size, 0);
});

test("current assignment and submission IDs are not model inputs; genuine choices and version remain", () => {
  const dir = mkdtempSync(join(tmpdir(), "kiko-human-tools-"));
  const path = join(dir, "config.json");
  const prior = process.env.KIKO_HUMAN_TOOLS_CONFIG;
  process.env.KIKO_HUMAN_TOOLS_CONFIG = path;
  function toolsFor(role) {
    writeFileSync(path, JSON.stringify({ mode: "task", work_role: role }), { mode: 0o600 });
    const tools = new Map();
    registerHumanTools({ on() {}, registerTool(tool) { tools.set(tool.name, tool); } });
    return tools;
  }
  function check(tool, required, optional = ["file_paths", "file_ids"]) {
    assert.deepEqual(tool.parameters.required, required);
    assert.deepEqual(Object.keys(tool.parameters.properties).sort(), [...required, ...optional].sort());
    assert.equal(tool.parameters.additionalProperties, false);
    assert.match(tool.parameters.properties.file_paths.description, /项目相对路径.*不传文件 ID/);
    assert.match(tool.parameters.properties.file_ids.description, /work_item_get_current.*文件 ID.*不传项目路径/);
    if (required.includes("expected_version")) {
      assert.deepEqual(tool.parameters.properties.expected_version, { type: "string", pattern: "^[1-9][0-9]*$" });
    }
    assert.equal(tool.executionMode, "sequential");
  }
  try {
    const ordinary = toolsFor("ordinary");
    assert.equal(ordinary.has("work_item_handoff"), false);
    assert.equal(ordinary.has("work_item_submit_result"), false);
    const assignee = toolsFor("assignee");
    check(assignee.get("work_item_handoff"), ["target_employee_id", "summary", "expected_version"]);
    check(assignee.get("work_item_submit_result"), ["expected_version", "result", "completion_evidence"]);
    const review = toolsFor("review");
    check(review.get("work_item_handoff"), ["target_employee_id", "summary", "expected_version"]);
    assert.equal(review.has("work_item_submit_result"), false);
    const reviewHandoff = review.get("work_item_handoff").description;
    assert.match(reviewHandoff, /优先选择本次成果的提交员工.*仍在名单中/);
    assert.match(review.get("work_item_handoff").parameters.properties.summary.description, /未达到的原验收标准.*不新增验收标准/);
    for (const role of [assignee]) {
      assert.match(role.get("work_item_handoff").parameters.properties.summary.description, /本环节已做.*不重抄前序摘要.*不写建议/);
    }
    for (const role of [assignee]) {
      assert.doesNotMatch(role.get("work_item_handoff").description, /优先选择本次成果的提交员工/);
    }
  } finally {
    if (prior === undefined) delete process.env.KIKO_HUMAN_TOOLS_CONFIG;
    else process.env.KIKO_HUMAN_TOOLS_CONFIG = prior;
    rmSync(dir, { recursive: true, force: true });
  }
});

test("legacy execution tool uses the same fallback guidance as Manager MCP", () => {
  const dir = mkdtempSync(join(tmpdir(), "kiko-human-routing-"));
  const path = join(dir, "config.json");
  const prior = process.env.KIKO_HUMAN_TOOLS_CONFIG;
  process.env.KIKO_HUMAN_TOOLS_CONFIG = path;
  try {
    writeFileSync(path, JSON.stringify({ mode: "task", token: "test-only" }), { mode: 0o600 });
    const tools = new Map();
    registerHumanTools({ on() {}, registerTool(tool) { tools.set(tool.name, tool); } });
    const contract = JSON.parse(readFileSync(new URL("../../backend/contracts/humanconfirmation/tools.json", import.meta.url), "utf8"));
    const name = "task_card_confirmation_list_candidates";
    const description = tools.get(name).description;
    assert.equal(description, contract.task.find((tool) => tool.name === name).description);
    assert.match(description, /人选不明确时使用 default_recipient/);
    assert.match(description, /没有默认人就报告阻塞/);
  } finally {
    if (prior === undefined) delete process.env.KIKO_HUMAN_TOOLS_CONFIG;
    else process.env.KIKO_HUMAN_TOOLS_CONFIG = prior;
    rmSync(dir, { recursive: true, force: true });
  }
});

test("task_card_confirmation_request rejects a duplicate approval choice without fencing and accepts corrected zero-field approval", async () => {
  const dir = mkdtempSync(join(tmpdir(), "kiko-human-mode-"));
  const path = join(dir, "config.json");
  const prior = process.env.KIKO_HUMAN_TOOLS_CONFIG;
  const priorFetch = globalThis.fetch;
  process.env.KIKO_HUMAN_TOOLS_CONFIG = path;
  try {
    writeFileSync(path, JSON.stringify({ mode: "task", token: "test-only", input: "fixture", url: "https://example.test/human" }), { mode: 0o600 });
    const tools = new Map();
    const hooks = new Map();
    registerHumanTools({ on(name, handler) { hooks.set(name, handler); }, registerTool(tool) { tools.set(tool.name, tool); } });
    const tool = tools.get("task_card_confirmation_request");
    assert.ok(tool.parameters.required.includes("type"));
    assert.ok(!tool.parameters.required.includes("questions"));
    assert.deepEqual(tool.parameters.properties.type.enum, ["approval", "form"]);
    assert.equal(tool.parameters.properties.decisionRequired, undefined);
    assert.equal(tool.parameters.properties.questionScope, undefined);
    assert.match(tool.description, /同意／拒绝是确认决定，不得作为一道题/);
    assert.match(tool.description, /type=form，questions 至少一道/);
    assert.match(tool.parameters.properties.goal.description, /简短问题（标题）/);
    assert.match(tool.parameters.properties.background.description, /独立的背景说明/);
    const calls = [];
    globalThis.fetch = async (_url, request) => {
      const body = JSON.parse(request.body);
      calls.push(body);
      return Response.json(body.operation === "request" ? {id: "demo"} : {fenced: true});
    };
    const questions = [{id: "approve", text: "是否批准", required: true, answerType: "choice", options: [
      {id: "approve", label: "同意"}, {id: "reject", label: "拒绝"},
    ]}];
    const mixed = await tool.execute("", { type: "approval", questions });
    assert.equal(mixed.isError, true);
    assert.equal(mixed.terminate, undefined);
    assert.match(JSON.parse(mixed.content[0].text).message, /不传 questions/);
    const emptyInformation = await tool.execute("", { type: "form", questions: [] });
    assert.equal(emptyInformation.isError, true);
    assert.match(JSON.parse(emptyInformation.content[0].text).message, /至少一道/);
    assert.deepEqual(calls, []);
    assert.equal(await hooks.get("before_provider_request")({}, { abort() { assert.fail("invalid answer closed the gate"); } }), undefined);
    const corrected = await tool.execute("", { type: "approval" });
    assert.equal(corrected.terminate, true);
    assert.deepEqual(calls, [
      { operation: "request", question: { decisionRequired: true } },
      { operation: "fenced", request_id: "demo" },
    ]);
  } finally {
    globalThis.fetch = priorFetch;
    if (prior === undefined) delete process.env.KIKO_HUMAN_TOOLS_CONFIG;
    else process.env.KIKO_HUMAN_TOOLS_CONFIG = prior;
    rmSync(dir, { recursive: true, force: true });
  }
});

test("task_card_confirmation_request translates a form and disallows forms during reapproval", async () => {
  const dir = mkdtempSync(join(tmpdir(), "kiko-human-form-"));
  const path = join(dir, "config.json");
  const prior = process.env.KIKO_HUMAN_TOOLS_CONFIG;
  const priorFetch = globalThis.fetch;
  process.env.KIKO_HUMAN_TOOLS_CONFIG = path;
  try {
    const config = { mode: "task", token: "test-only", input: "fixture", url: "https://example.test/human" };
    const ask = (flags) => {
      writeFileSync(path, JSON.stringify({ ...config, ...flags }), { mode: 0o600 });
      const tools = new Map();
      registerHumanTools({ on() {}, registerTool(tool) { tools.set(tool.name, tool); } });
      return tools.get("task_card_confirmation_request");
    };
    const calls = [];
    globalThis.fetch = async (_url, request) => {
      const body = JSON.parse(request.body);
      calls.push(body);
      return Response.json(body.operation === "request" ? { id: "demo" } : { fenced: true });
    };
    const form = { type: "form", candidateId: "recipient", rules_version: "3",
      questions: [{ id: "slot", text: "几点？", required: true, answerType: "number" }] };
    const reapproval = ask({ reapproval_only: true });
    assert.deepEqual(reapproval.parameters.properties.type.enum, ["approval"]);
    assert.equal(reapproval.parameters.properties.questions, undefined);
    assert.equal((await reapproval.execute("", form)).isError, true);
    assert.deepEqual(calls, []);
    const approval = ask({});
    assert.equal((await approval.execute("", form)).terminate, true);
    const { type: _type, ...expected } = form;
    assert.deepEqual(calls, [
      { operation: "request", question: { ...expected, decisionRequired: false } },
      { operation: "fenced", request_id: "demo" },
    ]);
  } finally {
    globalThis.fetch = priorFetch;
    if (prior === undefined) delete process.env.KIKO_HUMAN_TOOLS_CONFIG;
    else process.env.KIKO_HUMAN_TOOLS_CONFIG = prior;
    rmSync(dir, { recursive: true, force: true });
  }
});

test("legacy chat exposes the same model values and forwards them for Manager validation", async () => {
  const dir = mkdtempSync(join(tmpdir(), "kiko-human-values-"));
  const path = join(dir, "config.json");
  const prior = process.env.KIKO_HUMAN_TOOLS_CONFIG;
  const priorFetch = globalThis.fetch;
  process.env.KIKO_HUMAN_TOOLS_CONFIG = path;
  try {
    writeFileSync(path, JSON.stringify({ mode: "chat", token: "test-only", input: "fixture", url: "https://example.test/human" }), { mode: 0o600 });
    const tools = new Map();
    const handlers = new Map();
    registerHumanTools({ on(name, handler) { handlers.set(name, handler); }, registerTool(tool) { tools.set(tool.name, tool); },
      unregisterMcpServer() {}, getActiveTools() { return []; }, getAllTools() { return []; } });
    await handlers.get("before_agent_start")({}, {});
    const tool = tools.get("task_card_confirmation_answer");
    const contract = JSON.parse(readFileSync(new URL("../../backend/contracts/humanconfirmation/tools.json", import.meta.url), "utf8"));
    const published = contract.chat.find(({ name }) => name === tool.name).inputSchema.properties.answers;
    assert.deepEqual(tool.parameters.properties.answers, published);
    const modelAnswers = [{ questionId: "time_slot", values: ["1"] }, { questionId: "locations", values: ["east", "west"] }];
    const answer = { decision: "information", version: "1", association: "current_message", questionDigest: "a".repeat(64) };
    globalThis.fetch = async (_url, request) => {
      assert.deepEqual(JSON.parse(request.body), { operation: "propose", request_id: "fixture", operationId: "submit-1", answer, modelAnswers });
      return Response.json({ state: "approved" });
    };
    const result = await tool.execute("", { request_id: "fixture", operationId: "submit-1", ...answer, answers: modelAnswers });
    assert.equal(JSON.parse(result.content[0].text).state, "approved");
  } finally {
    globalThis.fetch = priorFetch;
    if (prior === undefined) delete process.env.KIKO_HUMAN_TOOLS_CONFIG;
    else process.env.KIKO_HUMAN_TOOLS_CONFIG = prior;
    rmSync(dir, { recursive: true, force: true });
  }
});

test("chat refresh removes revoked or failed turn grants before the model runs", async () => {
  const dir = mkdtempSync(join(tmpdir(), "kiko-chat-turn-"));
  const path = join(dir, "config.json");
  const prior = process.env.KIKO_HUMAN_TOOLS_CONFIG;
  process.env.KIKO_HUMAN_TOOLS_CONFIG = path;
  const handlers = new Map(), active = new Map(), requests = [];
  const name = "task_delegation";
  const tool = "task_delegation_create_session";
  const write = (input, expected = [tool], extra = {}) => writeFileSync(path, JSON.stringify({
    mode: "chat", input, chat_clock: "clock for " + input, chat_mcp: { [name]: {
      url: "https://example.test/mcp", headers: { Authorization: "Bearer " + input }, required_tools: expected,
    }, ...extra },
  }), { mode: 0o600 });
  try {
    write("first");
    registerHumanTools({
      on(event, handler) { handlers.set(event, handler); },
      unregisterMcpServer(server) { active.delete(server); },
      registerMcpServer(server, config) {
        active.set(server, "mcp__" + server + "__" + tool);
        requests.push(config.headers.Authorization);
      },
      getActiveTools() { return [...active.values()]; },
      getAllTools() { return [...active.values()].map((name) => ({ name, exposure: "direct" })); },
    });
    const start = handlers.get("before_agent_start"), provider = handlers.get("before_provider_request");
    let aborted = 0;
    const abort = () => { aborted++; };
    const project = handlers.get("context_with_system");
    const system = { role: "system", sections: { preamble: "stable" } };
    const user = { role: "user", content: "relative date" };
    const messages = [system, user];
    await start({}, { abort });
    assert.equal(active.size, 1);
    assert.deepEqual(project({ messages }).messages, [
      { role: "system", sections: { preamble: "stable", kiko_chat_clock: "clock for first" } }, user,
    ]);
    assert.deepEqual(system.sections, { preamble: "stable" });
    write("failed");
    await assert.rejects(start({}, { signal: AbortSignal.abort(), abort }), /kiko_chat_mcp_unavailable/);
    assert.equal(active.size, 0);
    assert.equal(project({ messages }), undefined);
    provider({}, { abort });
    assert.equal(aborted, 2);
    write("recovered");
    await start({}, { abort });
    provider({}, { abort });
    assert.equal(project({ messages }).messages[0].sections.kiko_chat_clock, "clock for recovered");
    assert.equal(aborted, 2);
    assert.deepEqual(requests, ["Bearer first", "Bearer recovered"]);
    write("missing-plugin", [tool], { plugin_offline: {
      url: "https://example.test/plugin", headers: {}, required_tools: ["search"],
    } });
    await start({}, { abort });
    assert.deepEqual([...active.keys()], [name]);
    assert.match(project({ messages: [system] }).messages[0].sections.kiko_chat_turn, /业务工具本轮连接不可用/);
    writeFileSync(path, JSON.stringify({ mode: "chat", input: "revoked" }));
    await start({}, { abort });
    assert.equal(active.size, 0);
    assert.equal(project({ messages }), undefined);
  } finally {
    if (prior === undefined) delete process.env.KIKO_HUMAN_TOOLS_CONFIG;
    else process.env.KIKO_HUMAN_TOOLS_CONFIG = prior;
    rmSync(dir, { recursive: true, force: true });
  }
});

test("task-card handoff fences one turn without parking the next input", async () => {
  const dir = mkdtempSync(join(tmpdir(), "kiko-card-handoff-"));
  const path = join(dir, "config.json");
  const prior = process.env.KIKO_HUMAN_TOOLS_CONFIG;
  const originalFetch = globalThis.fetch;
  const hooks = new Map(), tools = new Map(), operations = [];
  let active = ["another_tool"];
  const write = (input) => writeFileSync(path, JSON.stringify({
    mode:"chat",input,card_confirmation_url:"https://example.test/human-tools",card_confirmation_token:"test-token",
  }), {mode:0o600});
  process.env.KIKO_HUMAN_TOOLS_CONFIG = path;
  try {
    write("first");
    registerHumanTools({
      on(name, hook) { hooks.set(name, hook); },
      registerTool(tool) { tools.set(tool.name, tool); },
      unregisterMcpServer() {},
      getActiveTools: () => active,
      setActiveTools(value) { active = value; },
      getAllTools: () => active.map(name=>({name,exposure:"direct"})),
    });
    const start = () => hooks.get("before_agent_start")({}, {abort(){assert.fail("turn should start");}});
    const branch = (names)=>({sessionManager:{getBranch:()=>[{type:"message",message:{role:"assistant",content:names.map(name=>({type:"toolCall",name}))}}]}});
    globalThis.fetch = async (_url, opts) => {
      const body = JSON.parse(opts.body);
      operations.push(body.operation);
      assert.equal(opts.headers["X-Kiko-Human-Input"],"first");
      if (body.operation==="card_handoff_candidates") {
        assert.deepEqual(body.arguments,{task_id:"same-card",q:"复核员工"});
        return {ok:true,json:async()=>({items:[]})};
      }
      if (body.operation==="card_handoff_prepare") {
        assert.deepEqual(body.arguments,{task_id:"same-card",target_employee_id:"employee-b",summary:"已核对原值",operation_id:"tool-invocation"});
        return {ok:true,json:async()=>({id:"transfer",task_id:"same-card"})};
      }
      assert.deepEqual(body.arguments,{boundary_id:"transfer"});
      return {ok:true,json:async()=>({fenced:true})};
    };
    await start();
    assert(active.includes("task_card_list_eligible_employees"));
    assert(!active.includes("work_item_handoff"));
    await tools.get("task_card_list_eligible_employees").execute("lookup",{task_id:"same-card",query:"复核员工"});
    assert.equal(hooks.get("tool_call")({toolName:"another_tool"},branch(["another_tool","task_card_handoff"])).block,true);
    assert.equal(hooks.get("tool_call")({toolName:"task_card_handoff"},branch(["task_card_handoff","task_card_confirmation_request"])).block,true);
    const receipt = await tools.get("task_card_handoff").execute("tool-invocation",{task_id:"same-card",target_employee_id:"employee-b",summary:"已核对原值"});
    assert.equal(receipt.terminate,true);
    assert.equal(receipt.details.work_boundary_id,"transfer");
    assert.deepEqual(operations,["card_handoff_candidates","card_handoff_prepare","card_handoff_fenced"]);
    write("second");
    await start();
    assert.equal(hooks.get("tool_call")({toolName:"another_tool"},branch(["another_tool"])),undefined);
  } finally {
    globalThis.fetch = originalFetch;
    if (prior===undefined) delete process.env.KIKO_HUMAN_TOOLS_CONFIG;
    else process.env.KIKO_HUMAN_TOOLS_CONFIG=prior;
    rmSync(dir,{recursive:true,force:true});
  }
});

test("card confirmation is turn-scoped, exclusive, and leaves the next chat turn open", async () => {
  const dir = mkdtempSync(join(tmpdir(), "kiko-card-confirm-"));
  const path = join(dir, "config.json");
  const prior = process.env.KIKO_HUMAN_TOOLS_CONFIG;
  const originalFetch = globalThis.fetch;
  const handlers = new Map(), tools = new Map(), operations = [];
  let active = ["other_tool"];
  const turn = (enabled) => writeFileSync(path, JSON.stringify({
    mode: "chat", input: "current-input",
    ...(enabled && { card_confirmation_token: "fixture", card_confirmation_url: "https://example.test/human-tools" }),
  }), { mode: 0o600 });
  process.env.KIKO_HUMAN_TOOLS_CONFIG = path;
  try {
    turn(true);
    registerHumanTools({
      on(event, handler) { handlers.set(event, handler); },
      registerTool(tool) { tools.set(tool.name, tool); },
      unregisterMcpServer() {},
      getActiveTools() { return active; },
      setActiveTools(value) { active = value; },
      getAllTools() { return active.map((name) => ({name, exposure: "direct"})); },
    });
    globalThis.fetch = async (_url, opts) => {
      const { operation, question } = JSON.parse(opts.body);
      operations.push(operation);
      if (operation === "request") assert.equal(question.task_id, "original-card");
      return { ok: true, json: async () => operation === "request" ? { id: "request" } : { fenced: true } };
    };
    const branch = (names) => ({
      sessionManager: { getBranch: () => [{type: "message", message: {
        role: "assistant", content: names.map((name) => ({ type: "toolCall", name })),
      }}] },
    });
    await handlers.get("before_agent_start")({}, {abort: () => assert.fail("unexpected abort")});
    assert(active.includes("task_card_confirmation_request"));
    assert.equal(handlers.get("tool_call")({toolName: "other_tool"}, branch(["other_tool","task_card_confirmation_request"])).block, true);
    assert.equal(handlers.get("tool_call")({toolName: "task_card_confirmation_request"}, branch(["other_tool","task_card_confirmation_request"])), undefined);
    const result = await tools.get("task_card_confirmation_request").execute("invocation", {type: "approval", task_id: "original-card"});
    assert.equal(result.terminate, true);
    assert.deepEqual(operations, ["request", "fenced"]);
    assert.equal(handlers.get("tool_call")({toolName: "other_tool"}, branch(["other_tool"])).block, true);
    turn(false);
    await handlers.get("before_agent_start")({}, {abort: () => assert.fail("unexpected abort")});
    assert(!active.includes("task_card_confirmation_request"));
    assert.equal(handlers.get("tool_call")({toolName: "other_tool"}, branch(["other_tool"])), undefined);
  } finally {
    globalThis.fetch = originalFetch;
    if (prior === undefined) delete process.env.KIKO_HUMAN_TOOLS_CONFIG;
    else process.env.KIKO_HUMAN_TOOLS_CONFIG = prior;
    rmSync(dir, {recursive: true, force: true});
  }
});
