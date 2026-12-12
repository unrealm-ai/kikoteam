export interface Hunk {
  anchor: string;
  before: string[];
  after: string[];
  eof: boolean;
  context: [number, number][];
}

export type Patch =
  | { kind: 'add'; path: string; content: string }
  | { kind: 'delete'; path: string }
  | { kind: 'update'; path: string; move?: string; hunks: Hunk[] };

const ADD = '*** Add File: ';
const DELETE = '*** Delete File: ';
const UPDATE = '*** Update File: ';
const MOVE = '*** Move to: ';
const END_OF_FILE = '*** End of File';

const invalid = () => new Error('Invalid Codex patch format.');

class PatchReader {
  private index = 0;

  constructor(private readonly lines: string[]) {}

  peek() {
    return this.lines[this.index];
  }

  take() {
    return this.lines[this.index++];
  }

  diff(anchor: string): Hunk {
    const hunk: Hunk = { anchor, before: [], after: [], eof: false, context: [] };
    let changed = false;
    while (true) {
      const line = this.peek();
      if (line?.trimEnd() === END_OF_FILE) {
        hunk.eof = true;
        this.take();
        break;
      }
      if (line === undefined || line.startsWith('***') || line.startsWith('@@')) break;
      const mark = line[0] ?? ' ';
      if (mark === ' ') hunk.context.push([hunk.before.length, hunk.after.length]);
      if (mark === ' ' || mark === '-') hunk.before.push(line.slice(1));
      if (mark === ' ' || mark === '+') hunk.after.push(line.slice(1));
      if (![' ', '-', '+'].includes(mark)) throw invalid();
      changed ||= mark !== ' ';
      this.take();
    }
    if (!changed) throw invalid();
    return hunk;
  }

  update(path: string): Patch {
    const next = this.peek();
    const move = next?.startsWith(MOVE) ? this.take()!.slice(MOVE.length) : undefined;
    const hunks: Hunk[] = [];
    if (/^[- +]/u.test(this.peek() ?? '')) hunks.push(this.diff(''));
    while (this.peek()?.startsWith('@@')) {
      const line = this.take()!.trimEnd();
      if (line !== '@@' && !line.startsWith('@@ ')) throw invalid();
      hunks.push(this.diff(line.slice(3)));
    }
    if (!hunks.length && move === undefined) throw invalid();
    return { kind: 'update', path, move, hunks };
  }

  operation(header: string): Patch {
    if (header.startsWith(DELETE)) return { kind: 'delete', path: header.slice(DELETE.length) };
    if (header.startsWith(UPDATE)) return this.update(header.slice(UPDATE.length));
    if (header.startsWith(ADD)) {
      const content: string[] = [];
      while (this.peek()?.startsWith('+')) content.push(this.take()!.slice(1) + '\n');
      return { kind: 'add', path: header.slice(ADD.length), content: content.join('') };
    }
    throw invalid();
  }
}

export function parsePatch(patch: string): Patch[] {
  if (Buffer.byteLength(patch) > 262144 || patch.includes('\0')) throw invalid();
  const lines = patch.replaceAll('\r\n', '\n').trim().split('\n');
  if (lines.shift()?.trim() !== '*** Begin Patch' || lines.pop()?.trim() !== '*** End Patch')
    throw invalid();
  const reader = new PatchReader(lines);
  const ops: Patch[] = [];
  for (let header = reader.take(); header !== undefined; header = reader.take()) {
    if (ops.length >= 32) throw new Error('A patch may change at most 32 files.');
    ops.push(reader.operation(header));
  }
  if (!ops.length) throw invalid();
  return ops;
}

function matches(
  source: string[],
  pattern: string[],
  from: number,
  normalize: (s: string) => string,
): number {
  if (!pattern.length) return from;
  const key = pattern.map(normalize);
  // Prefix table keeps matching linear even for large repeated text.
  const prefix = new Uint32Array(key.length);
  for (let i = 1, j = 0; i < key.length; i++) {
    while (j && key[i] !== key[j]) j = prefix[j - 1]!;
    if (key[i] === key[j]) j++;
    prefix[i] = j;
  }
  for (let i = from, j = 0; i < source.length; i++) {
    const value = normalize(source[i]!);
    while (j && value !== key[j]) j = prefix[j - 1]!;
    if (value === key[j]) j++;
    if (j === key.length) return i - j + 1;
  }
  return -1;
}

const normalizePunctuation = (line: string) =>
  line
    .trim()
    .replace(/[‐‑‒–—―−]/gu, '-')
    .replace(/[‘’‚‛]/gu, "'")
    .replace(/[“”„‟]/gu, '"')
    .replace(/[\u00a0\u2002-\u200a\u202f\u205f\u3000]/gu, ' ');

function locate(source: string[], lines: string[], from: number, eof = false): number {
  if (lines.length > source.length - from) return -1;
  const start = eof ? source.length - lines.length : from;
  for (const normalize of [
    (s: string) => s,
    (s: string) => s.trimEnd(),
    (s: string) => s.trim(),
    normalizePunctuation,
  ]) {
    const index = matches(source, lines, start, normalize);
    if (index >= 0) return index;
  }
  return -1;
}

function position(lines: string[], hunk: Hunk, from: number) {
  if (hunk.anchor) {
    const anchor = locate(lines, [hunk.anchor], from);
    if (anchor < 0) throw new Error('Patch anchor does not match the current file.');
    from = anchor + 1;
  }
  let { before, after } = hunk;
  let index = before.length ? locate(lines, before, from, hunk.eof) : lines.length;
  if (index < 0 && before.at(-1) === '') {
    before = before.slice(0, -1);
    if (after.at(-1) === '') after = after.slice(0, -1);
    index = locate(lines, before, from, hunk.eof);
  }
  if (index < 0) throw new Error('Patch context does not match the current file.');
  return { index, before, after };
}

export function patchText(original: string, hunks: Hunk[]): string {
  if (!hunks.length) return original;
  const parts = original.split(/(\r\n|\n|\r)/u);
  const ending = parts[1] ?? '\n';
  const texts: string[] = [];
  const lines: string[] = [];
  for (let i = 0; i < parts.length; i += 2) {
    const text = parts[i]!;
    if (i === parts.length - 1 && !text) break;
    texts.push(text);
    lines.push(text + (parts[i + 1] ?? ending));
  }
  const out: string[] = [];
  let cursor = 0;
  for (const hunk of hunks) {
    const { index, before, after } = position(texts, hunk, cursor);
    out.push(lines.slice(cursor, index).join(''));
    const context = new Map(hunk.context.map(([old, next]) => [next, old]));
    for (const [i, text] of after.entries()) {
      const old = context.get(i);
      out.push(old !== undefined && old < before.length ? lines[index + old]! : text + ending);
    }
    cursor = index + before.length;
  }
  out.push(lines.slice(cursor).join(''));
  return out.join('');
}
