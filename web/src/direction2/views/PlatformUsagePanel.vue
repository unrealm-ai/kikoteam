<script setup lang="ts">
import { computed, inject, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, NCheckbox, NInput, NInputNumber, NSelect, NSkeleton, NSwitch, useDialog } from 'naive-ui';
import { usageApi, type UsageResource, type UsageChannel } from '../api/agent-usage';
import { D2ApiError } from '../api/client';
import PlatformSelectedSubjects from '../components/PlatformSelectedSubjects.vue';
import PlatformIdentityPicker from '../components/PlatformIdentityPicker.vue';
import { toUsageSelector, type SelectionCandidate } from '../api/selectors';
import { t } from '../i18n';

const props = defineProps<{ workspace: string; employeeId: string; canManage: boolean }>();
const emit = defineEmits<{ close: [] }>(), dialog = useDialog();
const data = ref<UsageResource>(), baseline = ref(''), error = ref(''), notice = ref(''), loading = ref(false), busy = ref(false), denied = ref(false);
const side = ref<'allow' | 'deny'>('allow');
let generation = 0, controller = new AbortController();
const labels = computed<Record<UsageChannel, string>>(() => ({
  web: t('common.channel.web'),
  feishu: t('common.channel.feishu'),
  dingtalk: t('common.channel.dingtalk'),
  wecom: t('common.channel.wecom'),
}));
const modeOptions = computed(() => [
  { label: t('channels.usage.modeAllowlist'), value: 'allowlist' },
  { label: t('channels.usage.modeAll'), value: 'all' },
]);
const sideOptions = computed(() => [
  { label: t('channels.usage.sideAllow'), value: 'allow' },
  { label: t('channels.usage.sideDeny'), value: 'deny' },
]);
const dirty = computed(() => !!data.value && JSON.stringify(data.value) !== baseline.value);
const writable = computed(() => props.canManage && !denied.value && !busy.value && !loading.value && !!data.value);
function picked(candidate: SelectionCandidate, includeDescendants: boolean) {
  if (!writable.value || !data.value) return;
  const subject = toUsageSelector(candidate.ref, includeDescendants);
  const list = data.value.usage_config.access[side.value];
  if (!list.some(s => JSON.stringify(s) === JSON.stringify(subject))) list.push(subject);
}
async function load() {
  const g = ++generation; controller.abort(); controller = new AbortController();
  loading.value = true; busy.value = false; data.value = undefined; error.value = ''; notice.value = ''; denied.value = !props.canManage;
  if (denied.value) { loading.value = false; return; }
  try {
    const r = await usageApi.get(props.workspace, props.employeeId, controller.signal);
    if (g !== generation) return;
    data.value = r; baseline.value = JSON.stringify(r);
  } catch (e) {
    if (g === generation) {
      error.value = e instanceof Error ? e.message : t('channels.shared.readFailed');
      denied.value = e instanceof D2ApiError && [401, 403].includes(e.status);
    }
  } finally { if (g === generation) loading.value = false; }
}
async function save() {
  if (!writable.value || !data.value) return false;
  const g = generation; busy.value = true; error.value = '';
  try {
    const r = await usageApi.save(props.workspace, props.employeeId, JSON.parse(JSON.stringify(data.value)), controller.signal);
    if (g !== generation) return false;
    data.value = r; baseline.value = JSON.stringify(r); notice.value = t('channels.usage.savedNotice'); return true;
  } catch (e) {
    if (g === generation) {
      error.value = e instanceof Error ? e.message : t('channels.shared.saveFailed');
      if (e instanceof D2ApiError && [401, 403].includes(e.status)) { denied.value = true; data.value = undefined; }
    }
    return false;
  } finally { if (g === generation) busy.value = false; }
}
function confirm(action: () => void) {
  if (busy.value) return;
  if (!dirty.value) { action(); return; }
  dialog.warning({
    title: t('channels.usage.unsavedTitle'),
    content: t('channels.usage.unsavedContent'),
    positiveText: t('common.confirm.discard'),
    negativeText: t('common.confirm.stay'),
    onPositiveClick: action
  });
}
function close() { confirm(() => emit('close')); }
const draft = { hasUnsaved: () => dirty.value || busy.value, getLabel: () => t('channels.usage.title'), save, discard: () => emit('close') };
const guard = inject<{ register: (v: typeof draft) => void; unregister: (v: typeof draft) => void }>('d2DraftGuard');
guard?.register(draft);
watch(() => [props.workspace, props.employeeId, props.canManage], () => void load(), { immediate: true });
onUnmounted(() => { ++generation; controller.abort(); guard?.unregister(draft); });
const sides = ['allow', 'deny'] as const, patterns = ['keywords', 'regexes'] as const, triggerChannels = ['web', 'feishu'] as const, historyChannels = ['web', 'feishu', 'wecom'] as const;
</script>

<template>
  <section class="usage">
    <header class="usage-header">
      <div>
        <h2>{{ t('channels.usage.title') }}</h2>
        <p class="field-note">{{ t('channels.usage.subtitle') }}</p>
      </div>
      <NButton size="small" secondary :disabled="busy" @click="close">{{ t('channels.shared.backToEmployees') }}</NButton>
    </header>

    <NSkeleton v-if="loading" text :repeat="4" />
    <NAlert v-if="error" type="error">{{ error }}</NAlert>
    <NAlert v-if="denied" type="warning">{{ t('channels.usage.adminOnly') }}</NAlert>
    <NAlert v-if="notice" type="success">{{ notice }}</NAlert>

    <template v-if="data && !denied">
      <fieldset class="ch-section">
        <legend class="fs-legend">{{ t('channels.usage.accessLegend') }}</legend>
        <div class="p-row">
          <div class="p-info">
            <strong>{{ t('channels.usage.groupBypassTitle') }}</strong>
            <p>{{ t('channels.usage.groupBypassDesc') }}</p>
          </div>
          <NSwitch v-model:value="data.usage_config.access.group_members_enabled" :disabled="!writable" />
        </div>
        <div class="usage-field">
          <span class="usage-field-label">{{ t('channels.usage.modeLabel') }}</span>
          <NSelect
            v-model:value="data.usage_config.access.mode"
            :disabled="!writable"
            :options="modeOptions"
          />
        </div>
        <div class="usage-field">
          <h3 class="usage-sub-title">{{ t('channels.usage.selectSubjects') }}</h3>
          <NSelect
            v-model:value="side"
            :disabled="!writable"
            :options="sideOptions"
          />
          <PlatformIdentityPicker
            :key="`people:${side}`"
            :workspace="workspace"
            :employee-id="employeeId"
            kind="people"
            purpose="usage"
            include-departments
            :disabled="!writable"
            @pick="picked"
            @revoked="denied = true"
          />
          <PlatformIdentityPicker
            :key="`groups:${side}`"
            :workspace="workspace"
            :employee-id="employeeId"
            kind="groups"
            purpose="usage"
            :disabled="!writable"
            @pick="picked"
            @revoked="denied = true"
          />
        </div>
        <div v-for="s in sides" :key="s" class="usage-field">
          <h3 class="usage-sub-title">{{ s === 'allow' ? t('channels.usage.allAllowRules') : t('channels.usage.allDenyRules') }}</h3>
          <PlatformSelectedSubjects
            :workspace="workspace"
            :employee-id="employeeId"
            :items="data.usage_config.access[s]"
            purpose="usage"
            :disabled="!writable"
            @remove="i => data!.usage_config.access[s].splice(i, 1)"
          />
        </div>
      </fieldset>

      <fieldset class="ch-section">
        <legend class="fs-legend">{{ t('channels.usage.triggerLegend') }}</legend>
        <div class="p-row">
          <div class="p-info">
            <strong>{{ t('channels.usage.mentionTitle') }}</strong>
            <p>{{ t('channels.usage.mentionDesc') }}</p>
          </div>
          <NSwitch v-model:value="data.usage_config.trigger.mention" :disabled="!writable" />
        </div>
        <div v-for="kind in patterns" :key="kind" class="usage-field">
          <div class="cs-header-flex">
            <h3 class="usage-sub-title">{{ kind === 'keywords' ? t('channels.usage.keywordsTitle') : t('channels.usage.regexesTitle') }}</h3>
            <NButton size="tiny" secondary :disabled="!writable || data.usage_config.trigger[kind].length >= 32" @click="data.usage_config.trigger[kind].push({ text: '', channels: ['feishu'] })">
              {{ kind === 'keywords' ? t('channels.usage.addKeyword') : t('channels.usage.addRegex') }}
            </NButton>
          </div>
          <article v-for="(r, i) in data.usage_config.trigger[kind]" :key="i" class="pattern-row">
            <NInput v-model:value="r.text" :disabled="!writable" :maxlength="256" size="small" style="flex: 1; min-width: 180px;" />
            <div class="pattern-channels">
              <NCheckbox
                v-for="c in triggerChannels"
                :key="c"
                :checked="r.channels.includes(c)"
                :disabled="!writable"
                @update:checked="v => r.channels = v ? [...r.channels, c] : r.channels.filter(x => x !== c)"
              >
                {{ labels[c] }}
              </NCheckbox>
            </div>
            <NButton size="tiny" quaternary type="error" :disabled="!writable" @click="data.usage_config.trigger[kind].splice(i, 1)">{{ t('common.action.remove') }}</NButton>
          </article>
        </div>
      </fieldset>

      <fieldset class="ch-section">
        <legend class="fs-legend">{{ t('channels.usage.historyLegend') }}</legend>
        <div class="p-row">
          <div class="p-info">
            <strong>{{ t('channels.usage.historyTitle') }}</strong>
            <p>{{ t('channels.usage.historyDesc') }}</p>
          </div>
          <NSwitch v-model:value="data.usage_config.history.enabled" :disabled="!writable" />
        </div>
        <div class="history-controls">
          <div class="pattern-channels">
            <NCheckbox
              v-for="c in historyChannels"
              :key="c"
              :checked="data.usage_config.history.channels.includes(c)"
              :disabled="!writable"
              @update:checked="v => data!.usage_config.history.channels = v ? [...data!.usage_config.history.channels, c] : data!.usage_config.history.channels.filter(x => x !== c)"
            >
              {{ labels[c] }}
            </NCheckbox>
          </div>
          <NInputNumber v-model:value="data.usage_config.history.limit" :min="1" :max="100" :clearable="false" :precision="0" :disabled="!writable" size="small" style="width: 140px;" />
        </div>
      </fieldset>
    </template>

    <footer class="usage-footer">
      <NButton :disabled="busy" @click="confirm(() => void load())">{{ t('common.action.reload') }}</NButton>
      <NButton type="primary" :loading="busy" :disabled="!writable || !dirty" @click="save">{{ t('channels.usage.save') }}</NButton>
    </footer>
  </section>
</template>

<style scoped>
@import '../components/workforce/workforce-shared.css';

.usage {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.usage-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
}

.usage-header h2 {
  margin: 0 0 4px 0;
  font-size: 18px;
  font-weight: 600;
}

.fs-legend {
  font-size: 14px;
  font-weight: 600;
  color: var(--id-text-primary);
  padding: 0 8px;
}

.usage-field {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.usage-field-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--id-text-secondary);
}

.usage-sub-title {
  margin: 4px 0 0 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--id-text-primary);
}

.pattern-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
}

.pattern-channels {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.history-controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  padding-top: 6px;
}

.usage-footer {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  flex-wrap: wrap;
}
</style>
