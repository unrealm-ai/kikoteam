import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { VERSION } from '@earendil-works/pi-coding-agent';
import { createFileTools } from '../dist/files.js';
import { describeTool } from '../dist/definitions.js';

const catalog = new URL('../../../agent-engine/internal/builtin/catalog.json', import.meta.url);
const generator = fileURLToPath(new URL('../dist/catalog.js', import.meta.url));

test('the generated Engine catalog matches the pinned Pi file factories', async () => {
  const snapshot = JSON.parse(await readFile(catalog, 'utf8'));
  const files = createFileTools('/workspace').map(describeTool);
  assert.equal(VERSION, '1.5.2');
  assert.equal(files.length, 6);
  assert.deepEqual(snapshot.tools.slice(0, files.length), files);
});

test('the generated Engine catalog matches the complete Runner catalog byte-for-byte', async () => {
  const expected = await readFile(catalog, 'utf8');
  assert.equal(
    execFileSync(process.execPath, [generator, '--all'], { encoding: 'utf8' }),
    expected,
  );
});
