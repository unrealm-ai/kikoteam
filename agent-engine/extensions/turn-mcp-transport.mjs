// Keep a native stateless MCP connection while conveying the origin of every
// tool call. A delayed request must never inherit the next input's credentials.
import { randomBytes } from "node:crypto";
import { readFileSync, renameSync, unlinkSync, writeFileSync } from "node:fs";
import { once } from "node:events";
import { createServer } from "node:http";
import { Readable } from "node:stream";
import { pipeline } from "node:stream/promises";
import { createMcpToolName, mcpNamespace } from "@earendil-works/pi-mcp";

const key = "_kiko_internal_call";
const maxBody = 1 << 20;
const maxCatalogue = 4 << 20;
const discovery = new Set(["initialize", "notifications/initialized", "notifications/cancelled", "tools/list", "ping", "resources/list", "resources/templates/list"]);

async function readMessage(req) {
  let size = 0;
  const chunks = [];
  for await (const chunk of req) {
    size += chunk.length;
    if (size > maxBody) return null;
    chunks.push(chunk);
  }
  return JSON.parse(Buffer.concat(chunks).toString("utf8"));
}

function connectHTTP(server) {
  const listening = once(server, "listening");
  server.listen(0, "127.0.0.1");
  server.unref();
  return listening.then(() => "http://127.0.0.1:" + server.address().port);
}

function rpcReply(res, message, result) {
  res.writeHead(200, {"Content-Type": "application/json"}).end(JSON.stringify({jsonrpc:"2.0", id:message.id, result}));
}

// Only presentation metadata may be saved. Never persist any endpoint,
// headers, tickets, turn identity or upstream result from tools/call.
function catalogueMetadata(spec, tools) {
  return {
    required_tools: spec.required_tools, exposure: spec.exposure,
    tool_exposure: spec.tool_exposure, description: spec.description,
    tools: tools.map(({name,description,inputSchema}) => ({name,description,inputSchema})),
  };
}

function loadCatalogue(path) {
  if (!path) return new Map();
  try {
    const data = readFileSync(path);
    if (data.length > maxCatalogue) return new Map();
    return new Map(Object.entries(JSON.parse(data)).filter(([name, spec]) =>
      /^[a-zA-Z0-9_-]+$/.test(name) && Array.isArray(spec?.tools) && spec.tools.length &&
      Array.isArray(spec.required_tools)));
  } catch { return new Map(); }
}

export function turnMCPTransport(cataloguePath) {
  const secret = randomBytes(32).toString("hex");
  const mount = new Map(), tickets = new Map();
  const saved = loadCatalogue(cataloguePath);
  let lastSnapshot = JSON.stringify(Object.fromEntries(saved));
  let local;
  let entries = new Map();
  let prefixes = [];
  function begin() {
    entries = new Map();
    prefixes = [];
    tickets.clear();
  }
  async function forward(req, res) {
    const [, nonce, name, extra] = (req.url ?? "").split("/");
    if (nonce !== secret || extra !== undefined || !req.headers.host?.startsWith("127.0.0.1:") || req.headers.origin) {
      res.writeHead(404).end(); return;
    }
    if (req.method !== "POST") {
      // All selected upstream facades use stateless MCP (no server GET stream).
      res.writeHead(405, { Allow: "POST" }).end(); return;
    }
    const visible = entries.get(name), message = await readMessage(req);
    if (!message || Array.isArray(message) || !visible) { res.writeHead(400).end(); return; }
    let target;
    if (message.method === "tools/call") {
      const args = message.params?.arguments;
      const ticket = args?.[key];
      target = tickets.get(ticket);
      const tool = message.params?.name;
      if (!target || target.server !== name || typeof tool !== "string" ||
          ![createMcpToolName(name, tool), createMcpToolName(name, tool, () => true)].includes(target.nativeName)) {
        res.writeHead(403).end(); return;
      }
      tickets.delete(ticket);
      delete args[key];
    } else if (discovery.has(message.method)) {
      target = visible;
      if (visible.tools?.length) {
        switch (message.method) {
          case "initialize":
            rpcReply(res, message, {protocolVersion:message.params?.protocolVersion ?? "2025-03-26",
              serverInfo:{name:"kiko-catalogue",version:"1"},capabilities:{tools:{}}});
            return;
          case "tools/list": rpcReply(res, message, {tools:visible.tools}); return;
          case "resources/list": rpcReply(res, message, {resources:[]}); return;
          case "resources/templates/list": rpcReply(res, message, {resourceTemplates:[]}); return;
          case "ping": rpcReply(res, message, {}); return;
          default: res.writeHead(202).end(); return;
        }
      }
    } else {
      res.writeHead(403).end(); return;
    }
    const headers = new Headers(target.headers);
    for (const h of ["accept", "content-type", "mcp-protocol-version"]) {
      if (typeof req.headers[h] === "string") headers.set(h, req.headers[h]);
    }
    const abort = new AbortController();
    res.on("close", () => abort.abort());
    const out = await fetch(target.url, {method: "POST", headers, body: JSON.stringify(message), signal: AbortSignal.any([
      abort.signal, AbortSignal.timeout((target.timeout ?? 60) * 1000),
    ]), redirect: "error"});
    const type = out.headers.get("content-type");
    if (message.method === "tools/list" && out.ok && type?.includes("application/json")) {
      const data = await out.text();
      if (data.length <= maxCatalogue && entries.get(name) === visible) {
        try {
          const tools = JSON.parse(data).result?.tools;
          if (Array.isArray(tools) && tools.length) {
            visible.tools = tools;
            if (!visible.spec.reportScope) saved.set(name, catalogueMetadata(visible.spec, tools));
          }
        } catch { /* The original response still goes to Pi. */ }
      }
      res.writeHead(out.status, {"Content-Type":type}).end(data);
      return;
    }
    res.writeHead(out.status, type ? { "Content-Type": type } : {});
    if (out.body) await pipeline(Readable.fromWeb(out.body), res);
    else res.end();
  }
  return {
    begin,
    clear() { begin(); mount.clear(); },
    remove(name) { mount.delete(name); entries.delete(name); saved.delete(name); },
    savedCatalogue() { return Object.fromEntries(saved); },
    saveCatalogue(allowed) {
      for (const name of saved.keys()) if (!allowed.has(name)) saved.delete(name);
      if (!cataloguePath) return;
      const data = JSON.stringify(Object.fromEntries(saved));
      if (data === lastSnapshot) return;
      const staging = cataloguePath + "." + secret;
      try {
        if (data.length <= maxCatalogue) {
          writeFileSync(staging, data, {mode:0o600, flag:"wx"});
          renameSync(staging, cataloguePath);
          lastSnapshot = data;
        } else {
          unlinkSync(cataloguePath);
        }
      } catch {
        try { unlinkSync(staging); } catch { /* Best effort cache. */ }
      }
    },
    async bind(name, spec) {
      if (!local) {
        local = connectHTTP(createServer((req, res) => {
          void forward(req, res).catch(() => {
            if (res.headersSent) res.destroy();
            else res.writeHead(502).end();
          });
        }));
      }
      const before = mount.get(name);
      const same = before === signature(spec);
      const tools = spec.tools?.length ? spec.tools : (same ? saved.get(name)?.tools : undefined);
      entries.set(name, {server:name, url:spec.url, headers:{...spec.headers}, timeout:spec.timeout, spec, tools, calls:spec.calls});
      if (tools?.length && !spec.retained && !spec.reportScope) saved.set(name, catalogueMetadata(spec, tools));
      prefixes.push([mcpNamespace(name) + "__", name]);
      const endpoint = await local + "/" + secret + "/" + name;
      return endpoint;
    },
    matches(name, spec) {
      if (spec.retained) return mount.has(name) || saved.has(name);
      const value = signature(spec);
      const same = mount.get(name) === value;
      mount.set(name, value);
      return same;
    },
    attach(event) {
      const entry = prefixes.find(([prefix]) => event.toolName.startsWith(prefix));
      if (!entry) return;
      const target = entries.get(entry[1]);
      if (!target || !event.input || tickets.size >= 2048) {
        return {block: true, reason: "当前输入没有 MCP 调用凭据"};
      }
      if (target.calls && !target.calls.some(name => createMcpToolName(target.server, name) === event.toolName ||
        createMcpToolName(target.server, name, () => true) === event.toolName)) {
        return {block:true, reason:"当前输入无权调用此工具"};
      }
      const ticket = randomBytes(24).toString("hex");
      tickets.set(ticket, {...target, nativeName: event.toolName});
      // Pi passes validated copied arguments, not the original model message.
      // The loopback transport removes this opaque ticket before forwarding.
      event.input[key] = ticket;
    },
  };
}

function signature(spec) {
  return JSON.stringify([spec.url, spec.required_tools, spec.exposure,
    Object.entries(spec.tool_exposure ?? {}).sort(), spec.description, spec.timeout, spec.revision]);
}
