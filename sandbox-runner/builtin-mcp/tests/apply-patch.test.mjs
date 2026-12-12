import assert from 'node:assert/strict';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { applyPatch } from '../dist/apply-patch.js';
import { parsePatch, patchText } from '../dist/patch-format.js';

const patch = (...lines) => ['*** Begin Patch', ...lines, '*** End Patch'].join('\n');

async function project(t) {
  const root = await mkdtemp(join(tmpdir(), 'kiko-patch-test-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  return root;
}

test('Codex patch creates, edits, moves and deletes files', async (t) => {
  const root = await project(t);
  await writeFile(join(root, 'edit.txt'), 'prefix   \r\nold\nlast\r\n');
  await writeFile(join(root, 'move.txt'), 'moved\n');
  await writeFile(join(root, 'delete.txt'), 'delete\n');
  const result = await applyPatch(
    root,
    patch(
      '*** Add File: nested/new.txt',
      '+new',
      '*** Update File: edit.txt',
      '@@',
      ' prefix',
      '-old',
      '+changed',
      ' last',
      '*** End of File',
      '*** Update File: move.txt',
      '*** Move to: nested/renamed.txt',
      '@@',
      '-moved',
      '+moved and edited',
      '*** Delete File: delete.txt',
    ),
  );
  assert.match(result, /Successfully applied patch/);
  assert.equal(await readFile(join(root, 'nested/new.txt'), 'utf8'), 'new\n');
  assert.equal(await readFile(join(root, 'edit.txt'), 'utf8'), 'prefix   \r\nchanged\r\nlast\r\n');
  assert.equal(await readFile(join(root, 'nested/renamed.txt'), 'utf8'), 'moved and edited\n');
  await assert.rejects(readFile(join(root, 'move.txt')), { code: 'ENOENT' });
  await assert.rejects(readFile(join(root, 'delete.txt')), { code: 'ENOENT' });
});

test('failed validation never changes earlier files in a multi-file patch', async (t) => {
  const root = await project(t);
  await writeFile(join(root, 'keep.txt'), 'unchanged\n');
  for (const [tail, error] of [
    [['*** Add File: keep.txt', '+overwrite'], /already exists/],
    [['*** Delete File: missing.txt'], /does not exist/],
    [['*** Update File: keep.txt', '@@', '-mismatch', '+replacement'], /does not match/],
    [['*** Add File: ./first.txt', '+duplicate'], /distinct files/],
  ]) {
    await assert.rejects(
      applyPatch(root, patch('*** Add File: first.txt', '+new', ...tail)),
      error,
    );
    await assert.rejects(readFile(join(root, 'first.txt')), { code: 'ENOENT' });
    assert.equal(await readFile(join(root, 'keep.txt'), 'utf8'), 'unchanged\n');
  }
});

test('native-style anchors, implicit first sections and EOF append', () => {
  const [p] = parsePatch(
    patch('*** Update File: demo.txt', '@@ title', '-old', '+new', '@@', '+last'),
  );
  assert.equal(patchText('title\nold\n', p.hunks), 'title\nnew\nlast\n');
  const [implicit] = parsePatch(patch('*** Update File: demo.txt', '-new', '+updated'));
  assert.equal(patchText('new', implicit.hunks), 'updated\n');
});

test('malformed syntax is rejected', () => {
  assert.throws(() => parsePatch('not a patch'), /format/);
  assert.throws(() => parsePatch(patch('*** Update File: text', '@@', '?line')), /format/);
});
