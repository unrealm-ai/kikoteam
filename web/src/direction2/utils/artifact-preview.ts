import type { TaskArtifact } from '../api/public-task';
import { t } from '../i18n';

export type ArtifactKind = 'markdown' | 'csv' | 'code' | 'image' | 'binary';

export interface ArtifactMeta {
  kind: ArtifactKind;
  badge: string;
  label: string;
  previewable: boolean;
}

const markdownExt = new Set(['md', 'markdown', 'mdx']);
const csvExt = new Set(['csv', 'tsv']);
const imageExt = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp']);
const codeExt = new Set([
  'json', 'txt', 'log', 'py', 'sh', 'bash', 'zsh', 'js', 'jsx', 'ts', 'tsx',
  'yaml', 'yml', 'xml', 'sql', 'go', 'html', 'css', 'scss', 'toml', 'ini', 'env',
]);

export function fileExtension(name: string): string {
  const base = name.split('/').pop() || name;
  const idx = base.lastIndexOf('.');
  return idx > 0 ? base.slice(idx + 1).toLowerCase() : '';
}

export function classifyArtifact(file: Pick<TaskArtifact, 'name' | 'size'>): ArtifactMeta {
  const ext = fileExtension(file.name);
  if (markdownExt.has(ext)) return { kind: 'markdown', badge: 'MD', label: t('chat.artifact.type.markdown'), previewable: true };
  if (csvExt.has(ext)) return { kind: 'csv', badge: ext.toUpperCase(), label: t('chat.artifact.type.csv'), previewable: true };
  if (imageExt.has(ext)) return { kind: 'image', badge: 'IMG', label: t('chat.artifact.type.image'), previewable: true };
  if (codeExt.has(ext)) {
    const badge = ext === 'json' ? 'JSON' : ext === 'txt' || ext === 'log' ? 'TXT' : 'CODE';
    return { kind: 'code', badge, label: ext === 'json' ? t('chat.artifact.type.json') : ext === 'txt' ? t('chat.artifact.type.plainText') : t('chat.artifact.type.codeText'), previewable: true };
  }
  return { kind: 'binary', badge: (ext || 'FILE').toUpperCase().slice(0, 4), label: t('chat.artifact.type.binary'), previewable: false };
}

export function formatArtifactSize(bytes?: number | null): string {
  if (bytes == null || !Number.isFinite(bytes)) return '';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export function parseCsvRows(raw: string, delimiter: string, maxRows = 200): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let field = '';
  let inQuotes = false;
  for (let i = 0; i < raw.length; i++) {
    const ch = raw[i]!;
    if (inQuotes) {
      if (ch === '"' && raw[i + 1] === '"') {
        field += '"';
        i++;
      } else if (ch === '"') {
        inQuotes = false;
      } else {
        field += ch;
      }
      continue;
    }
    if (ch === '"') {
      inQuotes = true;
    } else if (ch === delimiter) {
      row.push(field);
      field = '';
    } else if (ch === '\r' && raw[i + 1] === '\n') {
      row.push(field);
      rows.push(row);
      if (rows.length >= maxRows) return rows;
      row = [];
      field = '';
      i++;
    } else if (ch === '\n' || ch === '\r') {
      row.push(field);
      rows.push(row);
      if (rows.length >= maxRows) return rows;
      row = [];
      field = '';
    } else {
      field += ch;
    }
  }
  if (field.length > 0 || row.length > 0) {
    row.push(field);
    rows.push(row);
  }
  return rows.filter(r => r.some(cell => cell.length > 0));
}
