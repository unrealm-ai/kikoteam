import assert from "node:assert/strict";
import { once } from "node:events";
import { createServer } from "node:http";
import { test } from "node:test";

import { turnMCPTransport } from "./turn-mcp-transport.mjs";

test("reused MCP rejects expired or missing call tickets and pins admitted calls to their input", async (t) => {
  let captured, resume;
  const arrived = new Promise(resolve => { captured = resolve; });
  const released = new Promise(resolve => { resume = resolve; });
  const seen = [];
  const upstream = createServer(async (req, res) => {
    for await (const _chunk of req) { /* drain */ }
    const token = req.headers.authorization;
    seen.push(token);
    if (token === "Bearer first") {
      captured();
      await released;
    }
    res.writeHead(200, {"Content-Type":"application/json"}).end("{}");
  });
  upstream.listen(0, "127.0.0.1");
  await once(upstream, "listening");
  t.after(() => { resume(); upstream.closeAllConnections(); upstream.close(); });
  const url = "http://127.0.0.1:" + upstream.address().port;
  const transport = turnMCPTransport();
  const spec = headers => ({url, headers, required_tools:["read"], revision:"1"});
  const endpoint = await transport.bind("example", spec({Authorization:"Bearer first"}));
  assert.equal(transport.matches("example", spec({Authorization:"Bearer first"})), false);
  assert.equal(transport.matches("example", spec({Authorization:"Bearer second"})), true);
  const args = () => {
    const input = {};
    transport.attach({toolName:"mcp__example__read", input});
    return input;
  };
  const invoke = arguments_ => fetch(endpoint, {method:"POST", headers: {"Content-Type":"application/json"}, body:JSON.stringify({
    jsonrpc:"2.0", id:1, method:"tools/call", params:{name:"read", arguments:arguments_},
  })});
  const delayed = args();
  const first = invoke(args());
  await arrived;
  transport.begin();
  assert.equal(await transport.bind("example", spec({Authorization:"Bearer second"})), endpoint);
  assert.equal((await invoke(delayed)).status, 403);
  assert.equal((await invoke({})).status, 403);
  const next = args();
  assert.equal((await invoke(next)).status, 200);
  assert.equal((await invoke(next)).status, 403);
  resume();
  assert.equal((await first).status, 200);
  assert.deepEqual(seen, ["Bearer first", "Bearer second"]);
});

test("cold report can restore a known schema without restoring execution authority", async (t) => {
  const {mkdtempSync, readFileSync, rmSync} = await import("node:fs");
  const {tmpdir} = await import("node:os");
  const {join} = await import("node:path");
  const dir = mkdtempSync(join(tmpdir(), "kiko-catalogue-"));
  t.after(() => rmSync(dir, {recursive:true, force:true}));
  const path = join(dir, "schemas.json");
  const spec = {
    url:"http://127.0.0.1:1/mcp",
    headers:{Authorization:"Bearer NEVER_SAVE"},
    required_tools:["search"],
    tools:[{name:"search",description:"configured search",inputSchema:{type:"object",properties:{}}}],
  };
  const ordinary = turnMCPTransport(path);
  ordinary.matches("fixture", spec);
  const endpoint = await ordinary.bind("fixture", spec);
  const rpc = (target, method, params) => fetch(target, {method:"POST",headers:{"Content-Type":"application/json"},
    body:JSON.stringify({jsonrpc:"2.0",id:1,method,params})});
  assert.deepEqual((await (await rpc(endpoint, "tools/list")).json()).result.tools, spec.tools);
  ordinary.saveCatalogue(new Set(["fixture"]));
  assert.doesNotMatch(readFileSync(path, "utf8"), /NEVER_SAVE|127\.0\.0\.1|authorization/i);

  const report = turnMCPTransport(path);
  const restored = await report.bind("fixture", {...report.savedCatalogue().fixture, headers:{}, calls:[], retained:true});
  assert.deepEqual((await (await rpc(restored, "tools/list")).json()).result.tools, spec.tools);
  assert.equal(report.attach({toolName:"mcp__fixture__search",input:{}}).block, true);
  assert.equal((await rpc(restored, "tools/call", {name:"search",arguments:{}})).status, 403);
  report.begin();
  report.saveCatalogue(new Set());
  assert.deepEqual(turnMCPTransport(path).savedCatalogue(), {});
});
