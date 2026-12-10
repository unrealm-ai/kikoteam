import { supportsEmployeeHarness } from '../api/models';
import { t } from '../i18n';
import type { DigitalEmployee, ExecutionEngine, ModelItem } from '../types';
import { getExecutionEngineMeta, isModelCompatibleWithEngine, normalizeExecutionEngine } from './presentation';

type ModelDraft = Pick<DigitalEmployee, 'executionEngine' | 'modelId' | 'modelName' | 'modelLocked'>;
type ModelValidation = { ok: true; engine: ExecutionEngine; modelName: string } | { ok: false; warning: string };

export function validateWorkforceModel(
  draft: ModelDraft, snapshot: Pick<ModelDraft, 'executionEngine' | 'modelId'> | null | undefined,
  models: readonly Pick<ModelItem, 'id' | 'name' | 'protocol' | 'enabled'>[], realPlatform: boolean,
): ModelValidation {
  const engine = normalizeExecutionEngine(draft.executionEngine);
  const meta = getExecutionEngineMeta(engine);
  if (realPlatform && draft.modelLocked) {
    return draft.modelId === snapshot?.modelId && engine === normalizeExecutionEngine(snapshot?.executionEngine)
      ? { ok: true, engine, modelName: draft.modelName }
      : { ok: false, warning: t('workforce.view.localModelLockedWarning') };
  }
  const selected = models.find(model => model.id === draft.modelId && model.enabled);
  if (!draft.modelId || !selected) {
    return { ok: false, warning: t('workforce.view.modelNotSelected', { engine: meta.shortLabel }) };
  }
  const compatible = realPlatform
    ? selected.protocol !== 'codex_local' && supportsEmployeeHarness(selected.protocol, engine)
    : isModelCompatibleWithEngine(selected.protocol, engine);
  if (!compatible) {
    return { ok: false, warning: t('workforce.view.modelIncompatible', {
      model: selected.name, engine: meta.shortLabel, protocol: meta.requiredProtocolLabel,
    }) };
  }
  return { ok: true, engine, modelName: selected.name };
}
