// Platform tools registered through the public Pi extension API.
import { readFileSync, unlinkSync, writeFileSync } from "node:fs";
import { performance } from "node:perf_hooks";
import { setTimeout } from "node:timers/promises";
import { createMcpToolName, mcpNamespace } from "@earendil-works/pi-mcp";

import { turnMCPTransport } from "./turn-mcp-transport.mjs";

// The same boundary policy is consumed by Engine receipt handling.
const boundaryRules = JSON.parse(readFileSync(new URL("../../contracts/harness/tool-boundary.json", import.meta.url), "utf8"));
const schema = (properties = {}, required = []) => ({ type: "object", properties, required, additionalProperties: false });
const string = { type: "string" };
const askName = "task_card_confirmation_request";
const replaceAskName = "task_card_confirmation_replace";
const handoffName = "task_card_handoff";
const handoffList = "task_card_list_eligible_employees";
const approvalMode = "审批用 type=approval，不传 questions。同意／拒绝是确认决定，不得作为一道题或一组选项。goal 是给确认人看的简短审批问题（标题），background 单独写背景。";
const informationMode = "提交表单（收集信息）用 type=form，questions 至少一道实际问题。选择题用 choice 或 multi_choice 并提供 options，文字或数字填空用 text 或 number。提交表单不能替代审批。";
function askQuestionModeError({ type, questions }, reapprovalOnly) {
  if (type === "approval") return questions === undefined ? "" : approvalMode;
  if (reapprovalOnly) return approvalMode;
  if (type !== "form") return approvalMode + informationMode;
  return Array.isArray(questions) && questions.length > 0 ? "" : informationMode;
}
const workServer = "work_items";
const workUnavailable = "[kiko_work_mcp_unavailable]";
const recipientsServer = "human_confirmation";
const recipientsUnavailable = "[kiko_human_mcp_unavailable]";
const historyUnavailable = "[kiko_task_space_history_mcp_unavailable]";
const taskServers = [
  { name: recipientsServer, url: "recipients_mcp_url", token: "recipients_mcp_token", header: "X-Kiko-Human-Input",
    tools: ["task_card_confirmation_list_candidates"], error: recipientsUnavailable },
  { name: "task_space_history", url: "task_space_history_url", token: "task_space_history_token", header: "X-Kiko-Task-Space-Input",
    tools: ["task_space_history_list_tasks", "task_space_history_get_task", "task_space_history_save_summary"], error: historyUnavailable },
];
const assistantUnavailable = "[kiko_assistant_mcp_unavailable]";
const assistantFamilies = [
  {
    name: "employee_management", endpoint: "platform", token: "employee_management_token",
    tools: ["get_employee", "list_employee_resources", "update_employee"],
    assistantTools: ["create_employee", "list_employees"],
  },
  {
    name: "assistant_demo", endpoint: "demo", token: "assistant_demo_token",
    tools: [
      "get_order", "get_logistics", "get_support_history", "get_meeting_notes", "get_release_plan",
      "list_project_chat", "get_incident_logs", "get_incident_metrics", "get_release_changes",
      "get_oncall_runbook", "rollback_release",
    ],
  },
];
const roleTools = {
  ordinary: [],
  assignee: ["work_item_list_handoff_employees", "work_item_get_current","work_item_read_file"],
  review: ["work_item_list_handoff_employees", "work_item_get_current","work_item_read_file", "work_item_accept"],
};

// Pi does not remove definitions from getAllTools: hiding makes them
// unreachable and removes them from getActiveTools. Check both surfaces.
const toolPrefix = (server) => mcpNamespace(server) + "__";
const visibleMCP = (pi, server) => new Set([
  ...pi.getActiveTools().filter((name) => name.startsWith(toolPrefix(server))),
  ...pi.getAllTools().filter((tool) => tool.name.startsWith(toolPrefix(server)) && tool.exposure !== "hidden").map((tool) => tool.name),
]);
async function waitForMCP(predicate, signal, unavailable, timeout = 3000) {
  const deadline = performance.now() + timeout;
  for (;;) {
    if (signal?.aborted) throw new Error(unavailable);
    if (predicate()) return;
    if (performance.now() >= deadline) throw new Error(unavailable);
    await setTimeout(20, undefined, { signal });
  }
}

function catalogueReady(pi, name, expected) {
  const active = new Set(pi.getActiveTools());
  const visible = visibleMCP(pi, name);
  return visible.size === expected.length && expected.every((tool) => {
    return [createMcpToolName(name, tool), createMcpToolName(name, tool, () => true)]
      .some((nativeName) => active.has(nativeName) && visible.has(nativeName));
  });
}

export async function refreshWorkMCP(pi, credentials, role, signal, transport) {
  const { work_mcp_url: url, work_mcp_token: token, input } = credentials;
  if (!url || !token || !input || credentials.work_role !== role || !Object.hasOwn(roleTools, role)) {
    throw new Error(workUnavailable);
  }
  await refreshTurnMCP(pi, workServer, url, { Authorization: "Bearer " + token, "X-Kiko-Work-Input": input },
    ["save_artifact_to_task_card", ...roleTools[role]], signal, workUnavailable, undefined, undefined, transport);
}

async function refreshTurnMCP(pi, server, url, headers, expected, signal, unavailable, toolExposure, timeout, transport, revision, tools) {
  const spec = {url, headers, timeout, revision, tools, required_tools: expected, tool_exposure: toolExposure};
  if (transport) {
    const same = transport.matches(server, spec);
    if (same) {
      await transport.bind(server, spec);
      return;
    }
  }
  // The built-in MCP extension handles this asynchronously. Remove the
  // old registration and observe tools hidden before testing freshness of
  // the new same-name tools. Old in-flight HTTP requests keep old headers.
  pi.unregisterMcpServer(server);
  await waitForMCP(() => visibleMCP(pi, server).size === 0, signal, unavailable);
  const endpoint = transport ? {url: await transport.bind(server, spec)} : {url, headers};
  pi.registerMcpServer(server, {...endpoint, ...(toolExposure ? {exposure: "hidden", toolExposure} : {exposure: "direct"}), ...(timeout ? {timeout} : {})});
  await waitForMCP(() => catalogueReady(pi, server, expected), signal, unavailable);
}

function removeAssistantMCP(pi) {
  for (const family of assistantFamilies) pi.unregisterMcpServer(family.name);
}

function assistantSpecs(credentials) {
  const turn = {};
  for (const family of assistantFamilies) {
    if (!credentials[family.token]) continue;
    if (!credentials.assistant_mcp_base_url || !credentials.input) throw new Error(assistantUnavailable);
    turn[family.name] = {
      url: credentials.assistant_mcp_base_url + "/" + family.endpoint,
      headers: {Authorization: "Bearer " + credentials[family.token], "X-Kiko-Assistant-Input": credentials.input},
      required_tools: family.tools,
    };
  }
  return turn;
}

async function refreshAssistantMCP(pi, credentials, signal) {
  // Engine sends the next prompt only after Pi agent_settled. Native Pi awaits
  // its tool batches before settling: no prior prepared call crosses this
  // registration boundary. A dispatched HTTP call captured its old transport.
  removeAssistantMCP(pi);
  await waitForMCP(() => assistantFamilies.every(({ name }) => visibleMCP(pi, name).size === 0), signal, assistantUnavailable);
  const active = assistantFamilies.filter((family) => credentials[family.token]);
  if (active.length === 0) return;
  const { assistant_mcp_base_url: base, input } = credentials;
  if (!base || !input) throw new Error(assistantUnavailable);
  for (const family of active) {
    pi.registerMcpServer(family.name, {
      url: base + "/" + family.endpoint,
      headers: { Authorization: "Bearer " + credentials[family.token], "X-Kiko-Assistant-Input": input },
      exposure: "direct",
    });
  }
  // Manager decides whether the management catalogue is the 3-tool local one
  // or the full 5-tool KIKO Web catalogue, using the signed current Input.
  await waitForMCP(() => active.every(({ name, tools, assistantTools }) =>
    catalogueReady(pi, name, tools) ||
      (assistantTools && catalogueReady(pi, name, [...tools, ...assistantTools])),
  ), signal, assistantUnavailable);
}

const chatUnavailable = "[kiko_chat_mcp_unavailable]";
const requiredChatMCP = new Set(["task_delegation", recipientsServer, "builtin"]);
const chatReadinessRecheckMS = 1000;

function recordChatReadiness(input, missing, elapsedMS, outcome, delegation) {
  const path = process.env.KIKO_HUMAN_TOOLS_CONFIG;
  if (!path || !input) return;
  // Best effort. Never serialize configuration, tool data or upstream errors.
  try {
    writeFileSync(path + ".mcp-readiness", JSON.stringify({
      input, missing, elapsed_ms: Math.round(elapsedMS), outcome, ...(delegation ? { delegation } : {}),
    }), { mode: 0o600 });
  } catch {
    // Diagnostic failures must not alter the catalog or authorization.
  }
}

function hasRequiredChatTools(pi, server, required) {
  const visible = visibleMCP(pi, server);
  const active = new Set(pi.getActiveTools());
  return required.length > 0 && required.every((tool) =>
    [createMcpToolName(server, tool), createMcpToolName(server, tool, () => true)]
      .some((name) => visible.has(name) && active.has(name)));
}

async function refreshChatMCP(pi, managed, credentials, signal, transport) {
  const turn = transport ? {...credentials.chat_mcp, ...assistantSpecs(credentials)} : credentials.chat_mcp ?? {};
  for (const [name, spec] of Object.entries(turn)) {
    if (transport && spec?.schema_only) turn[name] = {...spec, retained:true, calls:[]};
  }
  if (transport && credentials.preserve_assistant_catalogue) {
    const saved = transport.savedCatalogue();
    for (const { name } of assistantFamilies) {
      if (saved[name] && !turn[name]) turn[name] = {...saved[name], headers:{}, calls:[], retained:true};
    }
  }
  if (transport && credentials.report_only) {
    // A report has no ordinary execution grants. Reuse only presentation
    // metadata, never a prior actor's bearer. Keep the two Manager-checked
    // interop calls used for delivery, and only if issued for this report.
    for (const [name, metadata] of Object.entries(transport.savedCatalogue())) {
      if (!turn[name]) turn[name] = {...metadata, headers:{}, calls:[], retained:true};
    }
    for (const [name, spec] of Object.entries(turn)) {
      turn[name] = {...spec, retained:spec.retained || spec.schema_only, reportScope:true,
        calls:name === "task_delegation" ?
          ["reply_with_files", "send_task_detail_link"] : []};
    }
  }
  const reset = [...managed].filter((server) => !transport || !turn[server] ||
    !transport.matches(server, turn[server]));
  for (const server of reset) {
    pi.unregisterMcpServer(server);
    transport?.remove(server);
    managed.delete(server);
  }
  if (reset.length) await waitForMCP(() => reset.every((server) => visibleMCP(pi, server).size === 0), signal, chatUnavailable);
  const discoveryStarted = performance.now();
  const tag = "task_delegation";
  const delegation = turn[tag] ? {
    catalogue_seen_ms: -1, required_visible_ms: -1, required_active_ms: -1,
    visible_count: 0, required_count: turn[tag].required_tools?.length ?? 0,
  } : undefined;
  function observeDelegation() {
    if (!delegation) return;
    const visible = visibleMCP(pi, tag);
    const active = new Set(pi.getActiveTools());
    const required = turn[tag].required_tools;
    const elapsed = Math.round(performance.now() - discoveryStarted);
    delegation.visible_count = visible.size;
    if (visible.size && delegation.catalogue_seen_ms < 0) delegation.catalogue_seen_ms = elapsed;
    const names = required.map(tool => [createMcpToolName(tag, tool), createMcpToolName(tag, tool, () => true)]);
    if (names.length && names.every(variants => variants.some(name => visible.has(name)))) {
      if (delegation.required_visible_ms < 0) delegation.required_visible_ms = elapsed;
      if (delegation.required_active_ms < 0 &&
          names.every(variants => variants.some(name => visible.has(name) && active.has(name)))) {
        delegation.required_active_ms = elapsed;
      }
    }
  }
  let connected = 0;
  for (const server of Object.keys(turn).sort()) {
    const spec = turn[server];
    if (!spec) continue;
    if (!credentials.input || (!spec.url && !spec.retained) || !spec.headers || !Array.isArray(spec.required_tools)) throw new Error(chatUnavailable);
    const url = transport ? await transport.bind(server, spec) : spec.url;
    if (managed.has(server)) continue;
    managed.add(server);
    connected++;
    transport?.matches(server, spec);
    pi.registerMcpServer(server, {
      url, ...(spec.timeout ? { timeout: spec.timeout } : {}), ...(!transport ? { headers: spec.headers } : {}), exposure: spec.exposure ?? "direct",
      ...(spec.tool_exposure ? { toolExposure: spec.tool_exposure } : {}),
      ...(spec.description ? { description: spec.description } : {}),
    });
  }
  const ready = (server) => hasRequiredChatTools(pi, server, turn[server].required_tools);
  const toolsReady = () => {
    observeDelegation();
    return [...managed].every(ready);
  };
  const remember = () => {
    if (transport && !credentials.report_only && !credentials.confirmation_only)
      transport.saveCatalogue(new Set(Object.keys(turn)));
  };
  if (transport && connected === 0 && reset.length === 0 && toolsReady()) {
    remember();
    observeDelegation();
    if (delegation) recordChatReadiness(credentials.input, [], performance.now() - discoveryStarted, "reused", delegation);
    return;
  }
  try {
    await waitForMCP(toolsReady, signal, chatUnavailable);
    if (delegation && delegation.required_active_ms >= 0) {
      recordChatReadiness(credentials.input, [], performance.now() - discoveryStarted, "ready", delegation);
    }
  } catch (err) {
    if (signal?.aborted) throw err;
    const requiredMissing = [...managed].filter((server) => requiredChatMCP.has(server) && !ready(server));
    // Let an existing registration settle, once. Do not reconnect or refresh
    // credentials, repeat a write, skip authorization, or reach the model early.
    if (requiredMissing.length > 0) {
      try {
        await waitForMCP(() => {
          observeDelegation();
          return [...managed].every((server) => !requiredChatMCP.has(server) || ready(server));
        },
          signal, chatUnavailable, chatReadinessRecheckMS);
      } catch (recheckError) {
        if (!signal?.aborted) recordChatReadiness(credentials.input, requiredMissing, performance.now() - discoveryStarted, "failed", delegation);
        throw recheckError;
      }
      recordChatReadiness(credentials.input, requiredMissing, performance.now() - discoveryStarted, "recovered", delegation);
    }
    if (!toolsReady()) {
      const missing = [...managed].filter((server) => !requiredChatMCP.has(server) && !ready(server));
      if (missing.length === 0) throw err;
      // Keep stable registrations. Known schemas are local, and discovery of
      // never-seen optional tools can settle without removing working ones.
      if (!transport) {
        for (const server of missing) {
          pi.unregisterMcpServer(server);
          managed.delete(server);
        }
        await waitForMCP(() => toolsReady() && missing.every((server) => visibleMCP(pi, server).size === 0), signal, chatUnavailable);
      }
      credentials.chat_turn_instruction = [credentials.chat_turn_instruction, credentials.relay_unavailable_notice].filter(Boolean).join("\n");
    }
  }
  remember();
}

// A bounded, JSON-only timing sidecar for the local Engine. Never persist hook
// payloads, provider URLs, headers, messages, or tool data.
function promptTiming() {
  let trace;
  let started;
  const save = () => {
    const path = process.env.KIKO_HUMAN_TOOLS_CONFIG;
    if (!path || !trace) return;
    try { writeFileSync(path + ".prompt-timing", JSON.stringify(trace), { mode: 0o600 }); } catch { /* diagnostics only */ }
  };
  return {
    reset() { trace = undefined; started = performance.now(); },
    ready(input) {
      if (typeof input !== "string" || input.length === 0 || input.length > 80) return;
      trace = { input, tools_ready_at_ms: Date.now(), tools_prepare_ms: Math.round(performance.now() - started) };
    },
    request() {
      if (!trace || trace.provider_request_hook_at_ms !== undefined) return;
      trace.provider_request_hook_at_ms = Date.now();
    },
    response() {
      if (!trace || trace.provider_request_hook_at_ms === undefined || trace.provider_response_hook_at_ms !== undefined) return;
      trace.provider_response_hook_at_ms = Date.now();
    },
    save,
  };
}

export default function humanTools(pi) {
  const config = () => JSON.parse(readFileSync(process.env.KIKO_HUMAN_TOOLS_CONFIG, "utf8"));
  const initial = config();
  const { mode, recipients_mcp, reapproval_only, token, work_role } = initial;
  const timing = promptTiming();
  const exclusive = new Set(boundaryRules[mode === "chat" ? "chat" : "task"].exclusive);
  pi.on("after_provider_response", () => timing.response());
  const scopedServers = taskServers.filter((server) => initial[server.url]).map((server) => ({ ...server, endpoint: initial[server.url] }));
  const relays = Object.entries(initial.relay_servers ?? {});
  async function call(credentials, operation, params, signal, work = false) {
    const timeout = AbortSignal.timeout(5000);
    const response = await fetch(work ? credentials.work_url : credentials.url, {
      method: "POST",
      headers: {
        Authorization: "Bearer " + (work ? credentials.work_token : credentials.token),
        "Content-Type": "application/json",
        [work ? "X-Kiko-Work-Input" : "X-Kiko-Human-Input"]: credentials.input,
      },
      body: JSON.stringify(work ? { operation, arguments: params } : { operation, ...params }),
      signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
      redirect: "error",
    });
    const data = await response.json();
    if (!response.ok) {
      const error = new Error(data.error?.message ?? "人工确认服务暂不可用");
      error.rejected = [400, 401, 403, 404, 409].includes(response.status);
      throw error;
    }
    return data;
  }

  const result = (data, extra) => ({ content: [{ type: "text", text: JSON.stringify(data) }], details: {}, ...extra });
  const register = (name, description, parameters, execute, extra) => {
    pi.registerTool({ name, label: name, description, parameters, execute, ...extra });
  };

  function registerAsk(getCredentials, closeGate, requireTask, markCardBoundary) {
    const questionFields = {
      ...(!reapproval_only ? { task_id: {type:"string",description:"任务卡 ID。已有任务卡务必填写；主对话必须填写。"} } : {}),
      candidateId: { type: "string", description: "确认职责列表中选定的候选 ID；没有明确匹配时使用有效默认确认人。" },
      rules_version: { type: "string", description: "与选定候选来自同一次查询的 version。" },
      type: { type: "string", enum: reapproval_only ? ["approval"] : ["approval", "form"], description: reapproval_only ? approvalMode : approvalMode + informationMode },
      background: { type: "string", description: "独立的背景说明：交代与这次确认直接相关的用户或触发器原始需求，不用重复标题，不披露无关内容。" },
      goal: { type: "string", description: "确认人实际需要回答的简短问题：审批写要决定什么，信息表单写需要补齐什么。" },
      knownFacts: { type: "array", description: "只列已完成或已核实的事实；明确哪些还没查实，不写猜测或新约束。没有事实就传空数组。", items: schema({ text: string, evidenceRefs: { type: "array", items: string } }, ["text"]) },
      ...(!reapproval_only ? { questions: { type: "array", description: "仅提交表单时必填，至少一道实际问题。审批不传。", minItems: 1, maxItems: 12, items: schema({
        id: string, text: string, required: { type: "boolean" }, answerType: { enum: ["text", "choice", "multi_choice", "boolean", "number"] },
        constraints: { type: "array", items: string },
        options: { type: "array", minItems: 1, maxItems: 20, items: schema({ id: string, label: string }, ["id", "label"]) },
      }, ["id", "text", "required", "answerType"]) } } : {}),
      completionCriteria: { type: "array", description: "仅写用户明确提供的标准；任务卡没有约定时可以省略，非任务卡确认沿用原要求。", items: string },
      proposedAction: { ...string, description: "获批后拟执行的具体动作；信息表单只写收到信息后的用途，不把填写表单视为操作授权。" },
      impactScope: { ...string, description: "写这次确认涉及的对象和影响范围，不扩大到其他任务、渠道或后续动作。" },
      ifNotConfirmed: string,
    };
    if (!reapproval_only) {
      const { candidateId: _candidate, rules_version: _rules, ...replacementFields } = questionFields;
      register(replaceAskName, "仅当用户要更改尚待确认的事项时调用。先用 task_card_get 取 pending_confirmation 的编号和版本。填写完整的新问题；沿用原确认人。旧单已回复不能更换，必要时在同一张任务卡重新发起。普通事实补充不要调用，不自行决定确认结论。结果未知先查同一张卡，不用新单 ID 重试旧动作。",
        schema({
          ...replacementFields,
          request_id: { type: "string", format: "uuid", description: "当前未处理的旧确认单 ID，不是任务卡 ID。" },
          request_version: { type: "string", pattern: "^[1-9][0-9]*$", description: "旧单当前版本，不是卡片版本。" },
        }, [...Object.keys(replacementFields).filter(name => name !== "questions" && name !== "completionCriteria"), "request_id", "request_version"]),
        async (_id, { request_id, request_version, ...question }, signal) => {
          const message = askQuestionModeError(question, false);
          if (message) return result({ status: "invalid_question_mode", code: "human_question_mode_conflict", message }, { isError: true });
          const { type, ...internalQuestion } = question;
          const credentials = getCredentials();
          const body = { request_id, request_version, question: { ...internalQuestion, decisionRequired: type === "approval" } };
          try {
            let receipt;
            try { receipt = await call(credentials, "replace", body, signal); }
            catch (error) {
              if (error.rejected || signal?.aborted) throw error;
              receipt = await call(credentials, "replace", body, signal);
            }
            return result({ status: receipt.state === "pending" ? "waiting_human" : receipt.state, request_id: receipt.id, request_version: receipt.version });
          } catch (error) {
            if (error.rejected || signal?.aborted) throw error;
            return result({ status: "replacement_unknown", task_id: question.task_id }, { isError: true });
          }
        }, { executionMode: "sequential" });
    }
    register(askName, reapproval_only
      ? "提交修改后的方案，向已选职责对应的确认人请求明确批准。交代目标、完成标准、拟执行动作和影响范围。" + approvalMode + "单独调用，成功后等待新批准。"
      : "向已选职责对应的确认人提问，每次只选一种模式。" + approvalMode + informationMode + "明确写出拟执行动作和影响范围。单独调用。任务卡等待确认；仍可回复用户，不继续待确认动作。",
      schema(questionFields, Object.keys(questionFields).filter((name) => name !== "questions" && name !== "completionCriteria" && (name !== "task_id" || requireTask))),
      async (_id, question, signal) => {
        const message = askQuestionModeError(question, reapproval_only);
        if (message) {
          return result({ status: "invalid_question_mode", code: "human_question_mode_conflict", message }, { isError: true });
        }
        const credentials = getCredentials();
        let ambiguous = false;
        try {
          const { type, ...internalQuestion } = question;
          const body = { question: { ...internalQuestion, decisionRequired: type === "approval" } };
          let request;
          try { request = await call(credentials, "request", body, signal); }
          catch (error) {
            if (error.rejected || signal?.aborted) throw error;
            ambiguous = true;
            request = await call(credentials, "request", body, signal);
          }
          if (!request?.id) throw new Error("missing confirmation receipt");
          if (question.task_id && markCardBoundary) markCardBoundary();
          else closeGate();
          return result({ status: "accepted", request_id: request.id }, {
            details: { human_request_id: request.id },
            ...(question.task_id && markCardBoundary ? {} : { terminate: true }),
          });
        } catch (error) {
          if (error.rejected && !ambiguous) throw error;
        }
        closeGate();
        return result({ status: "human_request_unresolved" }, {
          details: { human_request_unresolved: true }, terminate: true, isError: true,
        });
      }, { executionMode: "sequential" });
  }

  function registerCardHandoff(getRound, closeGate, markCardBoundary) {
    const credentials = () => {
      const round = getRound();
      if (!round?.card_confirmation_token) throw new Error("本轮无任务卡交接权限");
      return {input: round.input, token: round.card_confirmation_token, url: round.card_confirmation_url};
    };
    const identifier = {type:"string", format:"uuid"};
    register(handoffList, "查指定任务卡可以交接的员工。只返回员工身份和职责；不派发任务。", schema({task_id:identifier,query:{type:"string",maxLength:100}}, ["task_id"]),
      async (_id,{task_id,query},signal)=>result(await call(credentials(),"card_handoff_candidates",{arguments:{task_id,q:query}},signal)));
    register(handoffName, "单独调用。把指定任务卡交给另一员工继续，不另建卡，也不要求原员工验收。原始需求从卡片读取，不自行添加目标、约束或验收标准。需要移交时，在 files 中填选中的项目文件路径，无需先保存到任务卡。不会自动转交前手的附件。",
      schema({task_id:identifier,target_employee_id:{...identifier,description:"从 task_card_list_eligible_employees 的返回中选择实际接手的员工 ID。"},summary:{type:"string",minLength:1,maxLength:4000,description:"只写已做且核实的事实、未完成的工作和未知结果；不重述任务卡的原始要求。"},files:{type:"array",maxItems:8,uniqueItems:true,description:"只列本次显式选中的当前项目文件，最多 8 个，合计 32 MiB。收到的交接附件先用 file_materialize 取到自己的项目，再选返回的路径。",items:schema({kind:{type:"string",enum:["project_file"]},path:{type:"string",minLength:1,maxLength:4096}},["kind","path"])}},["task_id","target_employee_id","summary"]),
      async (id,args,signal)=>{
        const auth = credentials();
        const body = {arguments:{...args,operation_id:id}};
        let ambiguous = false;
        try {
          let receipt;
          try { receipt = await call(auth,"card_handoff_prepare",body,signal); }
          catch (error) {
            if (error.rejected || signal?.aborted) throw error;
            ambiguous = true;
            receipt = await call(auth,"card_handoff_prepare",body,signal);
          }
          if (!receipt?.id || !receipt?.task_id) throw new Error("missing handoff receipt");
          markCardBoundary();
          return result({state:"accepted",task_id:receipt.task_id}, {details:{work_boundary_id:receipt.id}});
        } catch(error) { if (error.rejected && !ambiguous) throw error; }
        closeGate();
        return result({state:"handoff_unresolved"}, {details:{work_boundary_unresolved:true},terminate:true,isError:true});
      }, {executionMode:"sequential"});
  }

  // Unscoped Runner and remote tools do not yet carry a trusted card ID.
  // Allow only Manager operations that re-authorize an explicit card scope.
  const cardScopedTool = (event) =>
    /^(?:mcp__task_cards__(?:task_card_(?:get|list|create|submit_result|supplement|stop)|save_artifact_to_task_card|file_materialize)|mcp__task_progress__task_card_update_progress|mcp__artifacts__save_artifact_to_task_card)$/.test(event.toolName) ||
    [replaceAskName, "task_card_confirmation_list_candidates"].includes(event.toolName);
  const cardBoundaryReason = "未绑定任务卡的操作暂不可用。可回复用户，或用明确的任务卡工具继续其他工作。";
  if (mode === "chat") {
    const managed = new Set();
    const transport = initial.stable_mcp ? turnMCPTransport(initial.catalogue_path) : undefined;
    pi.on("agent_end", () => { timing.save(); transport?.begin(); });
    let current;
    let cardGate = false;
    let cardBoundary = false;
    const cardCredentials = () => {
      if (!current?.card_confirmation_token) throw new Error("当前轮无权发起任务卡确认");
      return {input: current.input, token: current.card_confirmation_token, url: current.card_confirmation_url};
    };
    if (pi.registerTool && !initial.confirmation_only) register("task_card_confirmation_list_candidates", "查询可处理任务卡确认的候选人与职责。选定 candidateId 和 version 后再调用 task_card_confirmation_request。", schema(),
      async (_id, _args, signal) => result(await call(cardCredentials(), "recipients", {}, signal)));
    if (pi.registerTool && !initial.confirmation_only) {
      registerAsk(cardCredentials, () => { cardGate = true; }, true, () => { cardBoundary = true; });
      registerCardHandoff(() => current, () => { cardGate = true; }, () => { cardBoundary = true; });
    }
    pi.on("tool_call", (event, ctx) => {
      const assistant = [...ctx.sessionManager.getBranch()].reverse().find((entry) => entry.type === "message" && entry.message.role === "assistant");
      const calls = assistant?.message?.content.filter((part) => part.type === "toolCall" && exclusive.has(part.name)) ?? [];
      if (cardGate) return {block: true, terminate: true, reason: current?.terminal_batch_notice ?? initial.terminal_batch_notice ?? ""};
      if (current?.card_confirmation_token && (calls.length > 1 || (calls.length === 1 && event.toolName !== calls[0].name))) {
        return {block: true, reason: current?.terminal_batch_notice ?? initial.terminal_batch_notice ?? ""};
      }
      if (cardBoundary && !cardScopedTool(event)) return {block: true, reason: cardBoundaryReason};
      return transport?.attach(event);
    });
    pi.on("before_agent_start", async (_event, ctx) => {
      timing.reset();
      current = undefined;
      cardGate = false;
      cardBoundary = false;
      transport?.begin();
      const path = process.env.KIKO_HUMAN_TOOLS_CONFIG;
      if (path) {
        try { unlinkSync(path + ".mcp-readiness"); } catch { /* best effort */ }
      }
      try {
        const next = config();
        await refreshChatMCP(pi, managed, next, ctx.signal, transport);
        try {
          if (!transport) await refreshAssistantMCP(pi, next, ctx.signal);
        } catch (err) {
          if (ctx.signal?.aborted) throw err;
          removeAssistantMCP(pi);
          await waitForMCP(() => assistantFamilies.every(({ name }) => visibleMCP(pi, name).size === 0), ctx.signal, assistantUnavailable);
          next.chat_turn_instruction = [next.chat_turn_instruction, next.assistant_unavailable_notice].filter(Boolean).join("\n");
        }
        if (!next.fixed_chat_catalog && pi.setActiveTools) {
          const names = new Set(pi.getActiveTools());
          for (const tool of [askName, replaceAskName, "task_card_confirmation_list_candidates", handoffName, handoffList]) {
            if (next.card_confirmation_token) names.add(tool);
            else names.delete(tool);
          }
          pi.setActiveTools([...names]);
        }
        current = Object.freeze(next);
        timing.ready(next.input);
      } catch {
        try {
          for (const server of managed) pi.unregisterMcpServer(server);
          managed.clear();
          transport?.clear();
          removeAssistantMCP(pi);
        } finally {
          await ctx.abort();
          throw new Error(chatUnavailable);
        }
      }
    });
    pi.on("before_provider_request", (_event, ctx) => {
      if (!current || cardGate) ctx.abort();
      else if (!ctx.signal?.aborted) timing.request();
    });
    pi.on("context_with_system", ({ messages }) => {
      const instruction = current?.chat_turn_instruction;
      const clock = current?.chat_clock;
      const [system, ...rest] = messages;
      if ((!instruction && !clock) || system?.role !== "system") return;
      const sections = { ...system.sections };
      const content = [clock, instruction].filter(Boolean).map((value) => value.trim()).filter(Boolean).join("\n\n");
      if (!content || !current?.chat_reminder_template) return;
      sections.kiko_chat_reminder = current.chat_reminder_template.replace("{{content}}", () => content);
      const projected = { ...system, sections };
      return { messages: [projected, ...rest] };
    });
    // Older backends used local confirmation tools rather than native MCP.
    // The existence of these local definitions affects the startup signature.
    if (!token) return;
    const credentials = () => {
      if (!current?.token) throw new Error(chatUnavailable);
      return current;
    };
    const operationId = { type: "string", pattern: "^[A-Za-z0-9_-]{1,64}$" };
    register("task_card_confirmation_list", "按创建时间倒序分页查询当前用户的确认单及当前消息证据。不带编号默认查 pending；提供编号但不传 status 时，精确查该单的待确认或已处理状态。明确传 status 时只查指定状态。已处理结果仅供查询。可传完整 ID 或短码精确定位。", schema({
        requestId: string, status: { enum: ["pending", "resolved"] }, page: { type: "integer", minimum: 1 }, pageSize: { type: "integer", minimum: 1, maximum: 50 },
      }), async (_id, { requestId, status, page, pageSize }, signal) =>
        result(await call(credentials(), "pending", { request_id: requestId, status, page, pageSize }, signal)));
    register("task_card_confirmation_answer", "提交当前消息中明确对应一张确认单的答复。先查询问题。每题统一传 values 字符串数组：选择题填选项 ID，单选及填空恰好一项，多选按实际选择传一项或多项。没有小题答案时传 answers: []。题目不明确就直接追问；若答复不完整或回执返回 explicit_decision_required，提交 needs_more 和 clarificationText，最终回复原样发出追问。approve 或 reject 的 text 只填用户明确提供的说明，没有就省略，不替用户写理由。revise 的 text 填入用户修改意见。每次提交指定当前消息内唯一的 operationId，例如 submit-1；超时用原标识查回执，原样重试沿用，变更内容用新标识。",
      schema({ request_id: string, operationId, version: string, questionDigest: string,
        association: { enum: ["current_message", "clarification", "unclear"] },
        decision: { enum: ["approve", "reject", "information", "needs_more", "revise"] },
        text: string, clarificationText: string, evidenceSegmentIds: { type: "array", items: string },
        answers: { type: "array", maxItems: 12, description: "提交实际表单答案；无小题答案传空数组。同意或拒绝写在 decision，不填进表单。", items: schema({ questionId: { ...string, description: "复制查询返回的业务小题 ID，不使用题目序号。" }, values: { type: "array", minItems: 1, maxItems: 20, uniqueItems: true, description: "单选和填空恰好一项；选择题传选项 ID，数字填空传数字字符串。", items: { type: "string", minLength: 1, maxLength: 2000 } } }, ["questionId", "values"]) },
      }, ["request_id", "operationId", "version", "questionDigest", "association", "decision", "answers"]),
      async (_id, { request_id, operationId, answers, ...answer }, signal) => result(await call(credentials(), "propose", { request_id, operationId, answer, modelAnswers: answers }, signal)));
    register("task_card_confirmation_receipt", "提交超时或结果未知时，按当前用户消息内的原提交标识和确认单 ID 查回执。unknown 表示暂未查到，已排队不代表任务完成。",
      schema({ request_id: string, operationId }, ["request_id", "operationId"]),
      async (_id, { request_id, operationId }, signal) => result(await call(credentials(), "receipt", { request_id, operationId }, signal)));
    return;
  }

  const transport = initial.stable_mcp ? turnMCPTransport(initial.catalogue_path) : undefined;
  const assistantManaged = new Set();
  pi.on("agent_end", () => { timing.save(); transport?.begin(); });
  let gate = false;
  let cardBoundary = false;
  let roundConfig;
  pi.on("before_agent_start", async (_event, ctx) => {
    timing.reset();
    gate = false;
    cardBoundary = false;
    transport?.begin();
    roundConfig = undefined;
    const assistant = mode === "task" && !reapproval_only;
    if (!work_role && !assistant) return;
    // Snapshot credentials for the entire native run. Do not reload mutable
    // credentials from a delayed tool or retry after a new Turn has opened.
    let failure = work_role ? workUnavailable : assistantUnavailable;
    try {
      const current = config();
      if (work_role) await refreshWorkMCP(pi, current, work_role, ctx.signal, transport);
      for (const server of scopedServers) {
        failure = server.error;
        if (!current.input || !current[server.token] || current[server.url] !== server.endpoint) throw new Error(failure);
        await refreshTurnMCP(pi, server.name, server.endpoint, {
          Authorization: "Bearer " + current[server.token], [server.header]: current.input,
        }, server.tools, ctx.signal, failure, undefined, undefined, transport);
      }
      if (assistant) {
        failure = assistantUnavailable;
        if (transport) await refreshChatMCP(pi, assistantManaged, {...current, chat_mcp: {}}, ctx.signal, transport);
        else await refreshAssistantMCP(pi, current, ctx.signal);
      }
      await Promise.all(relays.map(async ([name, { url, toolExposure, timeout, revision, tools }]) => {
        // A disconnected optional plugin should not block an unrelated task.
        try {
          const headers = current.relay_headers?.[name];
          if (!headers?.Authorization) throw new Error("Missing relay credentials");
          await refreshTurnMCP(pi, name, url, headers, Object.keys(toolExposure), ctx.signal, "Relay unavailable", toolExposure, timeout, transport, revision, tools);
        } catch {
          if (ctx.signal?.aborted) throw new Error("Relay discovery cancelled");
          // No grant is bound when absent. The loopback rejects any use of
          // the previous name; transient failures don't deregister schemas.
        }
      }));
      roundConfig = Object.freeze(current);
      timing.ready(current.input);
    } catch {
      gate = true;
      try {
        transport?.clear();
        assistantManaged.clear();
        if (work_role) pi.unregisterMcpServer(workServer);
        for (const server of scopedServers) pi.unregisterMcpServer(server.name);
        for (const [name] of relays) pi.unregisterMcpServer(name);
        if (assistant) removeAssistantMCP(pi);
      } finally {
        await ctx.abort();
        throw new Error(failure);
      }
    }
  });
  pi.on("tool_call", (event, ctx) => {
    const assistant = [...ctx.sessionManager.getBranch()].reverse().find((entry) => entry.type === "message" && entry.message.role === "assistant");
    const boundaries = assistant?.message?.content.filter((part) => part.type === "toolCall" && exclusive.has(part.name)) ?? [];
    if (gate) return {block: true, terminate: true, reason: roundConfig?.terminal_batch_notice ?? initial.terminal_batch_notice ?? ""};
    if (boundaries.length > 1 || (boundaries.length === 1 && event.toolName !== boundaries[0].name)) {
      const legacy = boundaries.some(call => call.name === "work_item_handoff" || call.name === "work_item_submit_result");
      return {block: true, ...(legacy ? {terminate: true} : {}), reason: roundConfig?.terminal_batch_notice ?? initial.terminal_batch_notice ?? ""};
    }
    if (cardBoundary && !cardScopedTool(event)) return {block: true, reason: cardBoundaryReason};
    return transport?.attach(event);
  });
  pi.on("before_provider_request", (_event, ctx) => {
    // A malformed or unknown sibling may bypass tool_call and prevent batch
    // termination. Keep the provider and all subsequent tools closed.
    if (gate) ctx.abort();
    else if (!ctx.signal?.aborted) timing.request();
  });

  if (initial.card_confirmation_token && !reapproval_only) registerCardHandoff(() => roundConfig, () => { gate = true; }, () => { cardBoundary = true; });

  if (work_role && work_role !== "ordinary" && !initial.card_confirmation_token) {
    const text = (maxLength) => ({ type: "string", minLength: 1, maxLength });
    const identifier = { type: "string", format: "uuid" };
    const version = { type: "string", pattern: "^[1-9][0-9]*$" };
    const fields = work_role === "ordinary" ? {
      title: { ...text(200), description: "简短标识当前事项，不新增要求。" },
      goal: { ...text(4000), description: "转交用户当前有效且获准共享的需求、限制和必要前提，优先保留关键原话。沿用最新确认结论，不把旧方案或自己的推断写成需求。" },
      criteria: { ...text(4000), description: "仅填写用户明确提出或确认的验收标准；没有额外约定时写「按用户原需求核对」，不自行制定指标或提交要求。" },
    }
      : { expected_version: version };
    const files = {
      file_paths: {type:"array",maxItems:32,items:text(4096),description:"选择本任务项目内要移交给下一环节的文件，填写项目相对路径。系统固定为提交时的版本；不传文件 ID。"},
      file_ids: {type:"array",maxItems:32,items:identifier,description:"从 work_item_get_current 返回的本环节获准 files 中，复制要继续移交的文件 ID；不传项目路径或用户附件 ID。"}
    };
    const summary = work_role === "review"
      ? "写出未达到的原验收标准、观察到的具体差异和可核实的证据，以及仍需达到的原要求。不新增验收标准或指定实现做法。"
      : "只记录本环节已做的工作、可核实的结果及证据，以及仍未完成或无法确认的事实；没有执行就如实说明。历史摘要由系统保留，不重抄前序摘要，不写建议、猜测或未约定的实现方案。";
    const handoff = { target_employee_id: identifier, summary: { ...text(4000), description: summary }, ...fields };
    register("work_item_handoff", work_role === "ordinary"
      ? "单独调用。当前任务确需另一位员工继续处理时使用。先用 work_item_list_handoff_employees 查询获准接手的员工，按职责和能力选择。受理后挂起原任务，成果会回到原任务验收。"
      : work_role === "review"
        ? "单独调用。按原标准验收失败时退回整改。先用 work_item_get_current 核对本次提交和版本（无需传提交 ID），用 work_item_list_handoff_employees 查询可接手名单，优先选择本次成果的提交员工（验收输入中的员工），前提是仍在名单中。若缺陷明确归属其他有资格的员工，可选择对应员工。原任务等待修订成果。"
        : "单独调用。当前事项确需下一位员工接手时使用。先用 work_item_get_current 核对本环节和版本（无需传环节 ID），再用 work_item_list_handoff_employees 按职责和能力选择接手员工。受理后结束当前环节。",
    schema({...handoff,...files}, Object.keys(handoff)), (id, args, signal) => workBoundary("handoff", id, args, signal), { executionMode: "sequential" });
    if (work_role === "assignee") {
      const submit = { ...fields, result: text(10000), completion_evidence: text(4000) };
      register("work_item_submit_result", "单独调用。成果准备好后提交给原发起任务验收，使用 work_item_get_current 返回的版本，无需传环节 ID。提交后结束当前环节。", schema({...submit,...files}, Object.keys(submit)),
        (id, args, signal) => workBoundary("submit", id, args, signal), { executionMode: "sequential" });
    }
  }

  async function workBoundary(operation, id, args, signal) {
    const credentials = roundConfig;
    if (!credentials || gate) throw new Error(workUnavailable);
    let ambiguous = false;
    try {
      const payload = { ...args, operation_id: id };
      let intent;
      try {
        intent = await call(credentials, operation, payload, signal, true);
      } catch (error) {
        if (error.rejected || signal?.aborted) throw error;
        ambiguous = true;
        intent = await call(credentials, operation, payload, signal, true);
      }
      if (!intent?.id) throw new Error("missing work boundary receipt");
      gate = true;
      return result({ status: "accepted", boundary_id: intent.id }, {
        details: { work_boundary_id: intent.id }, terminate: true,
      });
    } catch (error) {
      if (error.rejected && !gate && !ambiguous) throw error;
    }
    gate = true;
    return result({ status: "work_boundary_unresolved" }, {
      details: { work_boundary_unresolved: true }, terminate: true, isError: true,
    });
  }

  if (!token) return;

  if (!recipients_mcp) {
    register("task_card_confirmation_list_candidates", "查看可用的确认职责范围。按问题语义匹配 items 的 questionScope，能够确定时使用对应 candidateId；没有匹配或人选不明确时使用 default_recipient 的 candidateId，默认范围无需匹配。没有默认人就报告阻塞。把选中的 candidateId 与 version 一同交给 task_card_confirmation_request。",
      schema(), async (_id, _args, signal) => result(await call(config(), "recipients", {}, signal)));
  }
  registerAsk(() => roundConfig ?? config(), ()=> { gate = true; }, false, () => { cardBoundary = true; });
}
