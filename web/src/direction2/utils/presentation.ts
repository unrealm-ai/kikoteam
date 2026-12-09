import type { ExecutionEngine, ModelItem, ModelProtocol } from '../types';
import { t, type MessageKey } from '../i18n';

export interface ExecutionEngineMeta {
  value: ExecutionEngine;
  label: string;
  shortLabel: string;
  supportedProtocols: ModelProtocol[];
  requiredProtocolLabel: string;
  protocolHint: string;
}

interface ExecutionEngineSpec {
  value: ExecutionEngine;
  labelKey: MessageKey;
  shortLabel: string;
  supportedProtocols: ModelProtocol[];
  requiredProtocolLabel: string;
  protocolHintKey: MessageKey;
}

const EXECUTION_ENGINE_SPECS: Record<ExecutionEngine, ExecutionEngineSpec> = {
  pi: {
    value: 'pi',
    labelKey: 'tasks.presentation.engine.pi.label',
    shortLabel: 'PI',
    supportedProtocols: ['chat_completions', 'openai_responses', 'anthropic_messages'],
    requiredProtocolLabel: 'Chat Completions / Responses / Anthropic Messages',
    protocolHintKey: 'tasks.presentation.engine.pi.protocolHint',
  },
  claudecode: {
    value: 'claudecode',
    labelKey: 'tasks.presentation.engine.claudecode.label',
    shortLabel: 'Claude Code',
    supportedProtocols: ['anthropic_messages'],
    requiredProtocolLabel: 'Anthropic Messages (/v1/messages)',
    protocolHintKey: 'tasks.presentation.engine.claudecode.protocolHint',
  },
  codex: {
    value: 'codex',
    labelKey: 'tasks.presentation.engine.codex.label',
    shortLabel: 'Codex',
    supportedProtocols: ['openai_responses'],
    requiredProtocolLabel: 'OpenAI Responses (/v1/responses)',
    protocolHintKey: 'tasks.presentation.engine.codex.protocolHint',
  },
};

export const EXECUTION_ENGINE_OPTIONS: Array<{ label: string; value: ExecutionEngine }> = [
  { get label() { return t(EXECUTION_ENGINE_SPECS.pi.labelKey); }, value: 'pi' },
  { get label() { return t(EXECUTION_ENGINE_SPECS.claudecode.labelKey); }, value: 'claudecode' },
  { get label() { return t(EXECUTION_ENGINE_SPECS.codex.labelKey); }, value: 'codex' },
];

export function normalizeExecutionEngine(engine?: string | null): ExecutionEngine {
  if (engine === 'codex' || engine === 'claudecode' || engine === 'pi') {
    return engine;
  }
  return 'pi';
}

export function getExecutionEngineMeta(engine?: ExecutionEngine | string | null): ExecutionEngineMeta {
  const spec = EXECUTION_ENGINE_SPECS[normalizeExecutionEngine(engine)];
  return {
    value: spec.value,
    label: t(spec.labelKey),
    shortLabel: spec.shortLabel,
    supportedProtocols: spec.supportedProtocols,
    requiredProtocolLabel: spec.requiredProtocolLabel,
    protocolHint: t(spec.protocolHintKey),
  };
}

export function isModelCompatibleWithEngine(
  protocol: ModelProtocol,
  engine: ExecutionEngine = 'pi'
): boolean {
  return getExecutionEngineMeta(engine).supportedProtocols.includes(protocol);
}

export function filterModelsByEngine<T extends Pick<ModelItem, 'id'|'name'|'enabled'|'isDefault'|'protocol'>>(
  models: T[],
  engine: ExecutionEngine = 'pi'
): T[] {
  return models.filter(m => m.enabled && isModelCompatibleWithEngine(m.protocol, engine));
}

export function resolveCompatibleModelId(
  models: Pick<ModelItem, 'id'|'name'|'enabled'|'isDefault'|'protocol'>[],
  engine: ExecutionEngine = 'pi',
  currentModelId?: string
): string {
  const compatible = filterModelsByEngine(models, engine);
  if (!compatible.length) return '';
  if (currentModelId && compatible.some(m => m.id === currentModelId)) {
    return currentModelId;
  }
  return compatible.find(m => m.isDefault)?.id || compatible[0]?.id || '';
}

export interface StatusMeta {
  label: string;
  tagType: 'success' | 'info' | 'warning' | 'error' | 'default';
  dotColor?: string;
}

export function getEmployeeStatusMeta(status?: string): StatusMeta {
  switch (status) {
    case 'active':
      return { label: t('common.state.running'), tagType: 'success', dotColor: '#10B981' };
    case 'pending_setup':
      return { label: t('tasks.presentation.employeeStatus.pendingSetup'), tagType: 'info', dotColor: '#3B82F6' };
    case 'warning':
      return { label: t('tasks.presentation.employeeStatus.warning'), tagType: 'warning', dotColor: '#F59E0B' };
    case 'disabled':
    default:
      return { label: t('common.state.disabled'), tagType: 'default', dotColor: '#94A3B8' };
  }
}

export function getTaskStatusMeta(status?: string): StatusMeta {
  switch (status) {
    case 'succeeded':
      return { label: t('common.state.completed'), tagType: 'success' };
    case 'running':
      return { label: t('common.state.running'), tagType: 'info' };
    case 'waiting_approval':
      return { label: t('tasks.presentation.taskStatus.waitingApproval'), tagType: 'warning' };
    case 'waiting_input':
      return { label: t('tasks.presentation.taskStatus.waitingInput'), tagType: 'warning' };
    case 'canceling':
      return { label: t('tasks.presentation.taskStatus.canceling'), tagType: 'warning' };
    case 'canceled':
      return { label: t('common.state.cancelled'), tagType: 'default' };
    case 'failed':
      return { label: t('tasks.presentation.taskStatus.failed'), tagType: 'error' };
    case 'rejected':
      return { label: t('tasks.presentation.taskStatus.rejected'), tagType: 'error' };
    case 'unknown':
    default:
      return { label: t('tasks.presentation.taskStatus.unknown'), tagType: 'warning' };
  }
}

export function getGatewayChannelStatusMeta(status?: string): StatusMeta {
  switch (status) {
    case 'online':
      return { label: t('tasks.presentation.gatewayStatus.online'), tagType: 'success' };
    case 'degraded':
      return { label: t('tasks.presentation.gatewayStatus.degraded'), tagType: 'warning' };
    case 'offline':
      return { label: t('tasks.presentation.gatewayStatus.offline'), tagType: 'error' };
    default:
      return { label: t('tasks.presentation.gatewayStatus.unknown'), tagType: 'default' };
  }
}

export function formatTimeShort(raw?: string): string {
  if (!raw) return '--';
  const trimmed = raw.trim();
  if (!trimmed) return '--';
  const match = /(?:^|\s|T)(\d{2}:\d{2}(?::\d{2})?)/.exec(trimmed);
  if (match && match[1]) return match[1];
  return trimmed;
}

export function parsePercentValue(raw?: string, fallback = 0): number {
  if (!raw) return fallback;
  const pctMatch = /(\d+(?:\.\d+)?)\s*%/.exec(raw);
  if (pctMatch && pctMatch[1]) {
    return Math.min(100, Math.max(0, Math.round(Number(pctMatch[1]))));
  }
  const ratioMatch = /(\d+(?:\.\d+)?)\s*(?:[A-Za-z]*)\s*\/\s*(\d+(?:\.\d+)?)/.exec(raw);
  if (ratioMatch && ratioMatch[1] && ratioMatch[2]) {
    const num = Number(ratioMatch[1]);
    const den = Number(ratioMatch[2]);
    if (Number.isFinite(num) && Number.isFinite(den) && den > 0) {
      return Math.min(100, Math.max(0, Math.round((num / den) * 100)));
    }
  }
  return fallback;
}

export interface TrendPoint {
  x: number;
  y: number;
  date: string;
}

export function parseTrendPathPoints(trendPath: string, trendDates: string[] = []): TrendPoint[] {
  if (!trendPath || !trendPath.trim()) return [];
  const matches = [...trendPath.matchAll(/[ML]\s*(-?\d+(?:\.\d+)?)[\s,]+(-?\d+(?:\.\d+)?)/gi)];
  return matches.map((m, idx) => ({
    x: Number(m[1]),
    y: Number(m[2]),
    date: trendDates[idx] ?? t('tasks.presentation.trend.point', { index: idx + 1 })
  }));
}

export interface ParsedSkillMarkdown {
  name: string;
  code: string;
  version: string;
  description: string;
  requiredToolTagsStr: string;
  promptTemplate: string;
}

export function parseSkillMarkdown(rawMarkdown: string): ParsedSkillMarkdown {
  const normalized = rawMarkdown.replace(/\r\n/g, '\n').trim();
  const fmMatch = /^---\n([\s\S]*?)\n---\n?([\s\S]*)$/.exec(normalized);

  const meta: Record<string, string> = {};
  let body = normalized;
  if (fmMatch && fmMatch[1] !== undefined) {
    body = (fmMatch[2] || '').trim();
    for (const line of fmMatch[1].split('\n')) {
      const sepIdx = line.indexOf(':');
      if (sepIdx > 0) {
        const k = line.slice(0, sepIdx).trim().toLowerCase();
        const v = line.slice(sepIdx + 1).trim().replace(/^['"]|['"]$/g, '');
        meta[k] = v;
      }
    }
  }

  const headingMatch = /^#\s+(.+)$/m.exec(body);
  const title = meta['name'] || meta['title'] || (headingMatch?.[1]?.trim() || t('tasks.presentation.skill.defaultTitle'));
  const codeBase = meta['code'] || meta['slug'] || title
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '');
  const code = codeBase || `custom_skill_${Date.now().toString(36)}`;
  const version = meta['version'] || 'v1.0.0';
  const description = meta['description'] || meta['desc'] || t('tasks.presentation.skill.defaultDescription', { title });
  const rawTools = meta['tools'] || meta['requiredtooltags'] || meta['required_tools'] || '';
  const requiredToolTagsStr = rawTools.replace(/^\[|\]$/g, '').split(',').map(s => s.trim().replace(/^['"]|['"]$/g, '')).filter(Boolean).join(', ');

  return {
    name: title,
    code,
    version,
    description,
    requiredToolTagsStr,
    promptTemplate: body || normalized
  };
}

export function paginateItems<T>(items: T[], page: number, pageSize: number): T[] {
  const safeSize = Math.max(1, pageSize);
  const safePage = Math.max(1, page);
  const offset = (safePage - 1) * safeSize;
  return items.slice(offset, offset + safeSize);
}
