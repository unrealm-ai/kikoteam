import { constants, type Stats } from 'node:fs';
import { access, lstat, mkdir, open, realpath, unlink, type FileHandle } from 'node:fs/promises';
import { dirname, isAbsolute, join } from 'node:path';
import { readFileSync } from 'node:fs';
import { parsePatch, patchText, type Patch } from './patch-format.js';
import type { StateGuard } from './state-guard.js';
import { FILE_BYTES } from './files.js';

interface Target {
  path: string;
  info?: Stats;
  file?: FileHandle;
}

interface Change {
  target: Target;
  destination?: Target;
  content?: string;
  label: string;
}

function missing(error: unknown): boolean {
  return !!error && typeof error === 'object' && 'code' in error && error.code === 'ENOENT';
}

function pathParts(path: string): string[] {
  const relative = path.replace(/^(?:\.\/)+/, '');
  const parts = relative.split('/');
  if (
    isAbsolute(relative) ||
    relative.includes('\\') ||
    parts.some((p) => !p || ['.', '..'].includes(p) || /\p{Cc}/u.test(p))
  )
    throw new Error('Patch paths must be relative project paths without traversal.');
  return parts;
}

async function statOptional(path: string): Promise<Stats | undefined> {
  try {
    return await lstat(path);
  } catch (error) {
    if (!missing(error)) throw error;
    return undefined;
  }
}

async function resolveTarget(root: string, raw: string, guard?: StateGuard): Promise<Target> {
  const parts = pathParts(raw);
  const leaf = parts.pop()!;
  let parent = root;
  for (const part of parts) {
    parent = join(parent, part);
    const info = await statOptional(parent);
    if (info && !info.isDirectory()) throw new Error('Patch parent must be a project directory.');
  }
  const path = join(parent, leaf);
  const info = await statOptional(path);
  if (info && (!info.isFile() || info.nlink !== 1))
    throw new Error('Patch targets must be regular, non-linked project files.');
  await guard?.path(path);
  return { path, info };
}

function sameTarget(a?: Stats, b?: Stats): boolean {
  if (!a || !b) return a === b;
  return (
    a.dev === b.dev &&
    a.ino === b.ino &&
    a.ctimeMs === b.ctimeMs &&
    a.mtimeMs === b.mtimeMs &&
    a.size === b.size
  );
}

async function pinFile(target: Target, update: boolean) {
  const accessMode = update ? constants.O_RDWR : constants.O_RDONLY;
  target.file = await open(target.path, accessMode | constants.O_NONBLOCK | constants.O_NOFOLLOW);
  if (!sameTarget(target.info, await target.file.stat())) throw new Error('Patch target changed.');
}

async function nearestWritableParent(root: string, path: string) {
  let parent = dirname(path);
  while (parent !== root && !(await statOptional(parent))) parent = dirname(parent);
  await access(parent, constants.W_OK | constants.X_OK);
}

async function preflight(
  root: string,
  op: Patch,
  used: Target[],
  guard?: StateGuard,
): Promise<Change> {
  const target = await resolveTarget(root, op.path, guard);
  used.push(target);
  if (op.kind === 'add') {
    if (target.info) throw new Error('Cannot add a file that already exists.');
    await nearestWritableParent(root, target.path);
    return { target, content: op.content, label: 'A ' + op.path };
  }
  if (!target.info) throw new Error('Cannot update or delete a file that does not exist.');
  if (op.kind === 'delete') {
    await nearestWritableParent(root, target.path);
    return { target, label: 'D ' + op.path };
  }
  if (target.info.size > FILE_BYTES) throw new Error('Patch target exceeds the file size limit.');
  await pinFile(target, op.move === undefined);
  await guard?.handle(target.file!);
  // The descriptor is already pinned, and the read is bounded even if
  // another tool appends to the file while this patch is being prepared.
  const buffer = Buffer.alloc(target.info.size + 1);
  let total = 0;
  while (total < buffer.length) {
    const { bytesRead } = await target.file!.read(buffer, total, buffer.length - total, total);
    if (!bytesRead) break;
    total += bytesRead;
  }
  if (total !== target.info.size) throw new Error('Patch target changed while being read.');
  const original = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(
    buffer.subarray(0, total),
  );
  if (original.includes('\0')) throw new Error('Patch updates require UTF-8 text.');
  const content = patchText(original, op.hunks);
  if (Buffer.byteLength(content) > FILE_BYTES)
    throw new Error('Patched text exceeds the file size limit.');
  if (op.move === undefined) return { target, content, label: 'M ' + op.path };
  const destination = await resolveTarget(root, op.move, guard);
  used.push(destination);
  if (destination.info) throw new Error('Cannot move a file onto an existing file.');
  await nearestWritableParent(root, target.path);
  await nearestWritableParent(root, destination.path);
  return { target, destination, content, label: 'R ' + op.path + ' -> ' + op.move };
}

async function verify(root: string, target: Target, guard?: StateGuard) {
  const current = await resolveTarget(root, target.path.slice(root.length + 1), guard);
  if (!sameTarget(target.info, current.info))
    throw new Error('Patch target changed before writing.');
}

async function create(target: Target, content: string, mode: number): Promise<void> {
  await mkdir(dirname(target.path), { recursive: true });
  const file = await open(target.path, 'wx', mode);
  try {
    await file.writeFile(content, 'utf-8');
  } finally {
    await file.close();
  }
}

async function commit(change: Change) {
  const { target, destination, content } = change;
  if (destination && content !== undefined) {
    await create(destination, content, target.info!.mode & 0o777);
    await unlink(target.path);
  } else if (!target.info && content !== undefined) {
    await create(target, content, 0o666);
  } else if (target.file && content !== undefined) {
    await target.file.truncate(0);
    await target.file.writeFile(content, 'utf-8');
  } else {
    await unlink(target.path);
  }
}

function validateDistinct(root: string, ops: Patch[]) {
  const seen = new Set<string>();
  for (const op of ops) {
    const names = op.kind === 'update' && op.move !== undefined ? [op.path, op.move] : [op.path];
    for (const raw of names) {
      const path = join(root, ...pathParts(raw));
      // A patch cannot use a path simultaneously as a file and parent.
      const key = path.normalize('NFC').toLowerCase();
      if ([...seen].some((p) => p === key || p.startsWith(key + '/') || key.startsWith(p + '/')))
        throw new Error('Patch paths must refer to distinct files.');
      seen.add(key);
    }
  }
}

export async function applyPatch(
  cwd: string,
  patch: string,
  signal?: AbortSignal,
  guard?: StateGuard,
) {
  const ops = parsePatch(patch);
  const root = await realpath(cwd);
  validateDistinct(root, ops);
  const used: Target[] = [];
  const changes: Change[] = [];
  try {
    let bytes = 0;
    for (const op of ops) {
      signal?.throwIfAborted();
      const change = await preflight(root, op, used, guard);
      bytes += Buffer.byteLength(change.content ?? '');
      if (bytes > 32 * 1024 * 1024) throw new Error('Patch exceeds the combined file size limit.');
      changes.push(change);
    }
    for (const target of used) await verify(root, target, guard);
    signal?.throwIfAborted();
    const done: string[] = [];
    for (const change of changes) {
      try {
        await verify(root, change.target, guard);
        if (change.destination) await verify(root, change.destination, guard);
        signal?.throwIfAborted();
        await commit(change);
        done.push(change.label);
      } catch {
        throw new Error(
          'Patch write interrupted. Inspect affected files before retrying.' +
            (done.length ? '\nCompleted:\n' + done.join('\n') : ''),
        );
      }
    }
    return 'Successfully applied patch:\n' + done.join('\n');
  } finally {
    await Promise.allSettled(used.flatMap((target) => (target.file ? [target.file.close()] : [])));
  }
}

interface PatchContract {
  name: 'apply_patch';
  description: string;
  inputSchema: Record<string, unknown>;
}

export function createApplyPatchTool(cwd: string, guard?: StateGuard) {
  const definition = JSON.parse(
    readFileSync(new URL('./assets/apply-patch.json', import.meta.url), 'utf8'),
  ) as PatchContract;
  return {
    name: definition.name,
    description: definition.description,
    parameters: definition.inputSchema,
    prepareArguments: undefined,
    async execute(_id: string, args: { patch: string }, signal?: AbortSignal) {
      try {
        const text = await applyPatch(cwd, args.patch, signal, guard);
        return { content: [{ type: 'text' as const, text }] };
      } catch (error) {
        if (error && typeof error === 'object' && 'code' in error && !signal?.aborted)
          throw new Error('Patch could not access a project file.');
        throw error;
      }
    },
  };
}
