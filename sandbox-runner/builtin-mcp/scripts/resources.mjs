import { mkdir, copyFile, chmod, readFile, writeFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { dirname, join } from 'node:path';

// Bundle KIKO's canonical inputs with the Runner's existing exit/result
// schemas. The runtime reads only this local artifact and never forwards the
// source metadata to a model.
const output = new URL('../dist/assets/', import.meta.url);
const inputs = new URL('../../../contracts/mcp/', import.meta.url);
const outputSchemas = JSON.parse(
  await readFile(
    new URL('../contracts/json-schema/builtin/tool-output-schemas.json', import.meta.url),
    'utf8',
  ),
);
const tools = await Promise.all(
  Object.entries(outputSchemas).map(async ([name, outputSchema]) => {
    const { description, inputSchema } = JSON.parse(
      await readFile(new URL(name + '.json', inputs), 'utf8'),
    );
    if (typeof description !== 'string' || inputSchema?.type !== 'object')
      throw new Error('Invalid canonical input definition for ' + name);
    return { name, description, inputSchema, outputSchema };
  }),
);
await mkdir(output, { recursive: true });
await writeFile(new URL('bash-tools.json', output), JSON.stringify({ tools }) + '\n');
const { description, inputSchema } = JSON.parse(
  await readFile(new URL('apply_patch.json', inputs), 'utf8'),
);
if (typeof description !== 'string' || inputSchema?.type !== 'object')
  throw new Error('Invalid canonical apply_patch definition.');
await writeFile(
  new URL('apply-patch.json', output),
  JSON.stringify({ name: 'apply_patch', description, inputSchema }) + '\n',
);
await copyFile(
  new URL('../contracts/json-schema/builtin/activity.json', import.meta.url),
  new URL('activity.json', output),
);

// The pinned macOS prebuild publishes spawn-helper without its executable
// bit. Package an executable copy, leaving shared installed dependencies alone.
if (process.platform === 'darwin') {
  const require = createRequire(import.meta.url);
  const { native } = require('node-pty');
  const root = dirname(require.resolve('node-pty/package.json'));
  const loaded = Object.keys(require.cache).find(
    (path) =>
      path.startsWith(root + '/') &&
      path.endsWith('/pty.node') &&
      require.cache[path].exports === native,
  );
  if (!loaded) throw new Error('PTY native module identity unavailable.');
  const helper = new URL('pty-spawn-helper', output);
  await copyFile(join(dirname(loaded), 'spawn-helper'), helper);
  await chmod(helper, 0o755);
}
