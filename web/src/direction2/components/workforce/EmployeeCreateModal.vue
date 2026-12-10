<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue';
import {
  NAlert, NButton, NForm, NFormItem, NInput, NModal, NSelect, useMessage,
  type FormInst, type FormRules
} from 'naive-ui';
import D2EmployeeAvatar from '../D2EmployeeAvatar.vue';
import { useWorkforcePorts } from '../../api/workforce-ports';
import { activeWorkspaceId } from '../../api/client';
import { realPlatform } from '../../api/platform';
import { defaultEmployeeHarness, isPiEmployeeModel } from '../../api/models';
import EmployeeHarnessField from './EmployeeHarnessField.vue';
import { getEmployeeRolePlaceholder } from '../../utils/workforce';
import { t } from '../../i18n';
import {
  EXECUTION_ENGINE_OPTIONS,
  filterModelsByEngine,
  getExecutionEngineMeta,
  resolveCompatibleModelId
} from '../../utils/presentation';
import { PORTRAIT_AVATAR_PRESETS, type DigitalEmployee, type ExecutionEngine, type ModelItem } from '../../types';

const props = defineProps<{
  canManage: boolean;
  modelsCatalog: Pick<ModelItem, 'id' | 'name' | 'enabled' | 'isDefault' | 'protocol'>[];
  showCreateModal: boolean;
}>();

const emit = defineEmits<{
  'update:showCreateModal': [value: boolean];
  created: [emp: DigitalEmployee];
  'load-models': [];
}>();

const { workforceApi } = useWorkforcePorts();
const message = useMessage();
const creating=ref(false);
let alive = true;
onUnmounted(() => { alive = false; });
const createFormRef = ref<FormInst | null>(null);

const enabledModels = computed(() => props.modelsCatalog.filter(m => m.enabled));

const CREATE_AVATAR_BATCH_SIZE = 12;

function shuffleList(items: string[]): string[] {
  const arr = [...items];
  for (let i = arr.length - 1; i > 0; i -= 1) {
    const j = Math.floor(Math.random() * (i + 1));
    [arr[i], arr[j]] = [arr[j]!, arr[i]!];
  }
  return arr;
}

function buildNextAvatarBatch(excludeList: string[] = []): string[] {
  const excluded = new Set(excludeList);
  const unseen = shuffleList(PORTRAIT_AVATAR_PRESETS.filter(av => !excluded.has(av)));
  if (unseen.length >= CREATE_AVATAR_BATCH_SIZE) {
    return unseen.slice(0, CREATE_AVATAR_BATCH_SIZE);
  }
  const rest = shuffleList(PORTRAIT_AVATAR_PRESETS.filter(av => excluded.has(av)));
  return [...unseen, ...rest].slice(0, CREATE_AVATAR_BATCH_SIZE);
}

const createAvatarBatch = ref<string[]>(PORTRAIT_AVATAR_PRESETS.slice(0, CREATE_AVATAR_BATCH_SIZE));

function initialModelId(engine: ExecutionEngine = 'pi') {
  return realPlatform
    ? resolveCompatibleModelId(props.modelsCatalog.filter(isPiEmployeeModel), 'pi')
    : resolveCompatibleModelId(props.modelsCatalog, engine);
}

const createForm = ref({
  name: '',
  role: '',
  avatar: PORTRAIT_AVATAR_PRESETS[0] || 'cn-v2-01',
  executionEngine: 'pi' as ExecutionEngine,
  modelId: initialModelId(),
  thinkingLevel: 'medium' as const
});

const compatibleModelsForCreate = computed(() =>
  realPlatform ? props.modelsCatalog.filter(m => m.enabled) : filterModelsByEngine(props.modelsCatalog, createForm.value.executionEngine)
);

const rolePlaceholder = computed(() => getEmployeeRolePlaceholder());

const createModelSelectOptions = computed(() =>
  compatibleModelsForCreate.value.map(m => ({
    label: m.isDefault ? t('workforce.create.modelDefaultLabel', { name: m.name }) : m.name,
    value: m.id
  }))
);

const createEngineMeta = computed(() =>
  getExecutionEngineMeta(createForm.value.executionEngine)
);

const selectedProtocol = computed(()=>props.modelsCatalog.find(m=>m.id===createForm.value.modelId)?.protocol);
function setCreateModel(id: string) {
  createForm.value.modelId = id;
  if (realPlatform) createForm.value.executionEngine = defaultEmployeeHarness(selectedProtocol.value);
}
function handleCreateEngineChange(engine: ExecutionEngine) {
  createForm.value.executionEngine = engine;
  createForm.value.modelId = resolveCompatibleModelId(
    props.modelsCatalog,
    engine,
    createForm.value.modelId
  );
}

const createRules = computed<FormRules>(() => ({
  name: [
    {
      required: true,
      whitespace: true,
      message: t('workforce.create.nameRequired'),
      trigger: ['blur', 'input']
    }
  ],
  modelId: [
    {
      required: true,
      message: t('workforce.create.modelRequired'),
      trigger: ['change', 'blur']
    }
  ]
}));

function shuffleCreateAvatarBatch() {
  const nextBatch = buildNextAvatarBatch(createAvatarBatch.value);
  createAvatarBatch.value = nextBatch;
  createForm.value.avatar = nextBatch[0] || 'cn-v2-01';
}

function resetCreateFormState() {
  const initialBatch = buildNextAvatarBatch();
  createAvatarBatch.value = initialBatch;
  createForm.value = {
    name: '',
    role: '',
    avatar: initialBatch[0] || 'cn-v2-01',
    executionEngine: 'pi',
    modelId: initialModelId(),
    thinkingLevel: 'medium'
  };
  createFormRef.value?.restoreValidation();
}

watch(
  () => props.showCreateModal,
  (open) => {
    if (open) {
      resetCreateFormState();
    }
  },
  { immediate: true }
);

watch(
  compatibleModelsForCreate,
  () => {
    if (props.showCreateModal && !compatibleModelsForCreate.value.some(m => m.id === createForm.value.modelId)) {
      setCreateModel(initialModelId(createForm.value.executionEngine));
    }
  }
);

async function handleCreateEmployee() {
  if(creating.value)return;
  const workspace=activeWorkspaceId.value;
  if(props.canManage===false){message.warning(t('workforce.create.memberRequired'));return;}
  if (!enabledModels.value.length) {
    message.warning(t('workforce.create.noEnabledModelsWarn'));
    return;
  }
  if (!compatibleModelsForCreate.value.length) {
    message.warning(
      t('workforce.create.noCompatibleModelsWarn', { protocol: createEngineMeta.value.requiredProtocolLabel })
    );
    return;
  }
  if (!createForm.value.name.trim()) {
    message.warning(t('workforce.create.nameRequired'));
    return;
  }
  const foundModel = compatibleModelsForCreate.value.find(m => m.id === createForm.value.modelId);
  if (!foundModel) {
    message.warning(t('workforce.create.selectCompatibleModelWarn'));
    return;
  }
  creating.value=true;
  try {
    try {
      await createFormRef.value?.validate();
    } catch {
      return;
    }
    if(!alive || workspace!==activeWorkspaceId.value || !props.showCreateModal)return;
    const newEmp = await workforceApi.createEmployee({
      name: createForm.value.name.trim(),
      role: createForm.value.role.trim() || t('workforce.create.defaultRole'),
      avatar: createForm.value.avatar,
      executionEngine: createForm.value.executionEngine,
      modelId: foundModel.id,
      modelName: foundModel.name,
      ...(realPlatform ? {} : {thinkingLevel: createForm.value.thinkingLevel})
    });
    if(!alive || workspace!==activeWorkspaceId.value)return;
    emit('update:showCreateModal', false);
    emit('created', newEmp);
    message.success(t('workforce.create.createdSuccess', { name: newEmp.name }));
  } catch (err) {
    if(alive && workspace===activeWorkspaceId.value)message.error(err instanceof Error ? err.message : t('workforce.create.createFailed'));
  }finally{creating.value=false;}
}

function close() {
  if (!creating.value) emit('update:showCreateModal', false);
}
</script>

<template>
  <NModal :show="showCreateModal" preset="card" :title="t('workforce.create.modalTitle')" style="width: min(540px, 94vw);" :closable="!creating" :mask-closable="!creating" :close-on-esc="!creating" @update:show="v => { if (!v) close() }">
    <NAlert v-if="!enabledModels.length" type="warning" :bordered="false" style="margin-bottom: 12px;">
      {{ t('workforce.create.noEnabledModelsAlert') }}
    </NAlert>
    <NForm ref="createFormRef" :model="createForm" :rules="createRules" label-placement="top" :disabled="creating">
      <NFormItem :label="t('workforce.create.avatarLabel')">
        <div class="create-avatar-select">
          <D2EmployeeAvatar :name="createForm.name || t('workforce.create.defaultAvatarName')" :preset="createForm.avatar" size="lg" />
          <div class="create-avatar-picker-body">
            <div class="av-mini-list">
              <button
                v-for="av in createAvatarBatch"
                :key="av"
                type="button"
                class="av-mini-btn"
                :class="{ active: createForm.avatar === av }"
                :title="t('workforce.create.selectAvatarTitle', { preset: av })"
                @click="createForm.avatar = av"
              >
                <D2EmployeeAvatar :name="createForm.name || 'AI'" :preset="av" size="sm" />
              </button>
            </div>
            <div class="av-mini-actions">
              <span class="av-batch-hint">{{ t('workforce.create.avatarBatchHint', { count: PORTRAIT_AVATAR_PRESETS.length }) }}</span>
              <NButton size="tiny" secondary @click="shuffleCreateAvatarBatch">
                {{ t('workforce.create.shuffleAvatars') }}
              </NButton>
            </div>
          </div>
        </div>
      </NFormItem>
      <NFormItem :label="t('workforce.create.nameLabel')" path="name">
        <NInput v-model:value="createForm.name" :placeholder="t('workforce.create.namePlaceholder')" />
      </NFormItem>
      <NFormItem :label="t('workforce.create.roleLabel')">
        <NInput
          v-model:value="createForm.role"
          type="textarea"
          :autosize="{ minRows: 5, maxRows: 12 }"
          :maxlength="2000"
          :placeholder="rolePlaceholder"
          :input-props="{ 'aria-label': t('workforce.create.roleLabel') }"
        />
      </NFormItem>
      <NFormItem v-if="!realPlatform" :label="t('workforce.create.engineLabel')" path="executionEngine">
        <div class="create-engine-field">
          <NSelect
            :value="createForm.executionEngine"
            :options="EXECUTION_ENGINE_OPTIONS"
            @update:value="v => handleCreateEngineChange((v as ExecutionEngine) || 'pi')"
          />
          <span v-if="!realPlatform || createForm.modelId" class="create-engine-hint">{{ createEngineMeta.protocolHint }}</span>
        </div>
      </NFormItem>
      <NFormItem :label="t('workforce.create.modelLabel')" path="modelId">
        <div class="create-engine-field">
          <NSelect
            :value="createForm.modelId || null"
            :disabled="canManage === false || !compatibleModelsForCreate.length"
            :options="createModelSelectOptions"
            :placeholder="realPlatform ? t('workforce.employees.modelSelectPlaceholder') : compatibleModelsForCreate.length ? t('workforce.create.modelPlaceholder') : t('workforce.create.modelUnavailablePlaceholder', { engine: createEngineMeta.shortLabel })"
            @update:value="v => setCreateModel(v || '')"
          />
          <span v-if="realPlatform" class="create-engine-hint">{{ t('workforce.create.modelUsageHint') }}</span>
          <NAlert v-if="realPlatform && createForm.modelId.startsWith('platform:') && modelsCatalog.find(m=>m.id===createForm.modelId)?.protocol!=='codex_local'" type="warning" :bordered="false" style="margin-top:6px">{{ t('workforce.create.officialModelBillingAlert') }}</NAlert>
          <NAlert
            v-if="enabledModels.length && !compatibleModelsForCreate.length"
            type="warning"
            :bordered="false"
            style="margin-top: 6px;"
          >
            {{ t('workforce.create.noCompatibleModelsAlert', { protocol: createEngineMeta.requiredProtocolLabel }) }}
          </NAlert>
        </div>
      </NFormItem>
      <NFormItem v-if="realPlatform && selectedProtocol" :label="t('workforce.employees.engineLabel')">
        <EmployeeHarnessField :protocol="selectedProtocol" :value="createForm.executionEngine === 'codex' ? 'codex' : 'pi'" @update:value="engine=>createForm.executionEngine=engine" />
      </NFormItem>
    </NForm>
    <template #footer>
      <div style="display: flex; justify-content: flex-end; gap: 8px; flex-wrap: wrap;">
        <NButton v-if="realPlatform" :disabled="creating" @click="emit('load-models')">{{ t('workforce.create.refreshModels') }}</NButton>
        <NButton :disabled="creating" @click="close">{{ t('common.action.cancel') }}</NButton>
        <NButton type="primary" :disabled="creating || canManage === false || !compatibleModelsForCreate.length || (realPlatform && !createForm.modelId)" :loading="creating" @click="handleCreateEmployee">{{ t('workforce.create.submitAction') }}</NButton>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.create-engine-field {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.create-engine-hint {
  font-size: 12px;
  line-height: 1.45;
  color: var(--id-text-secondary);
}

.create-avatar-select {
  display: flex;
  align-items: flex-start;
  gap: 14px;
  width: 100%;
  flex-wrap: wrap;
}

.create-avatar-picker-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.av-mini-list {
  display: grid;
  grid-template-columns: repeat(6, max-content);
  gap: 8px;
}

.av-mini-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.av-batch-hint {
  font-size: 12px;
  color: var(--id-text-muted);
}

@media (max-width: 520px) {
  .av-mini-list {
    grid-template-columns: repeat(4, max-content);
  }
}

.av-mini-btn {
  background: var(--id-bg-surface);
  border: 2px solid var(--id-border-subtle);
  border-radius: 50%;
  cursor: pointer;
  padding: 2px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  transition: border-color var(--id-transition-fast), background var(--id-transition-fast);
}

.av-mini-btn:hover {
  border-color: var(--id-border-strong);
}

.av-mini-btn:focus-visible {
  outline: none;
  box-shadow: var(--id-focus-ring);
}

.av-mini-btn.active {
  border-color: var(--id-accent-primary);
  background: var(--id-accent-primary-soft);
}
</style>
