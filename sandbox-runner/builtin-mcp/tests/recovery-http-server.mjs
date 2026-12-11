// Use the real HTTP window and Bash supervisor without starting an unused
// file worker. The regular HTTP suite checks the full packaged executable.
import { once } from 'node:events';
import { readFile } from 'node:fs/promises';
import { configuration } from '../dist/config.js';
import { startHttp } from '../dist/http.js';
import { ProcessManager } from '../dist/process/manager.js';

const spec = JSON.parse(await readFile(process.argv[3], 'utf8'));
const { process: config } = configuration(spec.launch_args, process.env);
const log = () => {};
const processes = new ProcessManager(config, log);
const host = await startHttp({
  config,
  processes,
  tools: [],
  log,
  worker: { close: async () => {} },
  host: spec.host,
  port: spec.port,
  allowedHosts: spec.allowed_hosts,
  discoveryToken: spec.discovery_token,
});
process.stderr.write(JSON.stringify({ msg: 'Builtin HTTP MCP ready', port: host.port }) + '\n');
await once(process, 'SIGTERM');
await host.close();
