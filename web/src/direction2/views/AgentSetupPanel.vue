<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, useMessage } from 'naive-ui';
import { activeWorkspaceId } from '../api/client';
import { platformRequest } from '../api/platform';
import type { Agent } from '../api/agents';
import { templatesApi, renderInstruction, type Setup, type Example } from '../api/templates';
import { pluginsApi, type Plugin } from '../api/capabilities';
import { useI18n } from '../i18n';
import PlatformPluginAccount from './PlatformPluginAccount.vue';

const props = defineProps<{ agent: Agent; canManage: boolean; canManageTemplates: boolean }>();
const emit = defineEmits<{ updated: [value: Agent]; navigate: [target: string, param?: string, targetId?: string]; dirty: [value: boolean]; busy: [value: boolean] }>();
const { t } = useI18n();
const message = useMessage(), setup = ref<Setup>(), error = ref(''), busy = ref(false), definitions = ref<{ plugin: Plugin; version: string }[]>([]);
let epoch = 0;
const accountDirty = ref<Record<string, boolean>>({});
const accountBusy = ref<Record<string, boolean>>({});
watch(() => Object.values(accountDirty.value).some(Boolean), v => emit('dirty', v));
watch(() => busy.value || Object.values(accountBusy.value).some(Boolean), v => emit('busy', v));
async function load() {
  const current = ++epoch; const w = activeWorkspaceId.value; error.value = ''; setup.value = undefined; definitions.value = [];
  try {
    const s = await templatesApi.setup(w, props.agent.id);
    const defs: { plugin: Plugin; version: string }[] = [];
    const seen = new Set<string>();
    for (const p of s.packages) {
      for (const pin of p.plugins) {
        if (seen.has(pin.plugin_id)) continue;
        seen.add(pin.plugin_id);
        const versions = await pluginsApi.versions(w, pin.plugin_id);
        const plugin = versions.items.find(x => x.version_id === pin.version_id);
        if (plugin) defs.push({ plugin, version: pin.version_id });
      }
    }
    if (current !== epoch) return;
    setup.value = s; definitions.value = defs;
  } catch (e) { if (current === epoch) error.value = e instanceof Error ? e.message : t('market.setup.loadFailed'); }
}
async function bindSelf() {
  if (!props.canManage || busy.value) return;
  const current=epoch; busy.value=true;
  try {
    const updated=await platformRequest<Agent>('/workspaces/'+activeWorkspaceId.value+'/agents/'+props.agent.id+'/payer-binding',{method:'PUT',body:JSON.stringify({confirm_self:true,version:props.agent.version})});
    if(current===epoch) emit('updated',updated);
  } catch(e){if(current===epoch)error.value=e instanceof Error?e.message:t('market.setup.payerBindFailed');}
  finally {busy.value=false;}
}
async function saveAs() {
  if (busy.value || !props.canManageTemplates) return;
  busy.value = true; const current = epoch;
  try {
    await templatesApi.fromAgent(activeWorkspaceId.value, props.agent);
    if (current !== epoch) return;
    message.success(t('market.setup.savedAsDraft'));
    busy.value = false; emit('busy', false); emit('navigate', 'market', 'workspace-drafts');
  } catch (e) { if (current === epoch) error.value = e instanceof Error ? e.message : t('market.setup.saveFailed'); }
  finally { if(current === epoch) busy.value = false; }
}
const issues = computed(() => setup.value?.issues || []);
const labels = computed<Record<string, string>>(() => ({
  available: t('market.setup.status.available'),
  unconfigured: t('market.setup.status.unconfigured'),
  payer_binding_required: t('market.setup.status.payerBindingRequired'),
  needs_connection: t('market.setup.status.needsConnection'),
  missing_operation: t('market.setup.status.missingOperation'),
  schema_changed: t('market.setup.status.schemaChanged'),
  resource_unavailable: t('market.setup.status.resourceUnavailable'),
  disabled: t('market.setup.status.disabled'),
}));
function statusLabel(code: string) {
  return labels.value[code] || code;
}
function canTry(ex: Example) { return !!setup.value && setup.value.access_allowed === true && setup.value.conversation_model.available === true && setup.value.task_model.available === true && ex.can_try === true; }
function tryTask(ex: Example) {
  if (!canTry(ex)) return;
  const text = ex.text;
  const p = props.agent.template_origin?.parameters || {};
  const rendered = renderInstruction({ instruction_template: text } as Parameters<typeof renderInstruction>[0], p);
  sessionStorage.setItem('kiko:template-trial:' + activeWorkspaceId.value + ':' + props.agent.id, rendered);
  emit('navigate', 'chat', undefined, props.agent.id);
}
watch(() => [activeWorkspaceId.value, props.agent.id, props.agent.version, props.agent.config_version], () => load(), { immediate: true });
onUnmounted(() => { ++epoch; emit('dirty', false); emit('busy', false); });
</script>

<template>
  <section class="setup-panel">
    <div class="setup-header">
      <h3>{{ t('market.setup.heading') }}</h3>
    </div>
    <NAlert v-if="error" type="error">
      {{ error }}
      <NButton size="small" style="margin-left: 8px;" @click="load()">{{ t('common.action.reload') }}</NButton>
    </NAlert>
    <template v-if="setup">
      <section v-if="setup.default_plugins?.length"><h4>{{ t('market.setup.defaultPluginsHeading') }}</h4>
        <p v-for="p in setup.default_plugins" :key="p.key">{{ p.name }} · {{ t('market.setup.officialPreset') }} · {{ statusLabel(p.status) }} <span v-if="p.edit_enabled">· {{ t('market.setup.supportsImageEdit') }}</span> <span v-if="p.credits_per_image">· {{ t('market.setup.creditsPerImage', { credits: Number(p.credits_per_image) }) }}</span><span v-if="p.credits_per_second">· {{ t('market.setup.creditsPerSecond', { credits: Number(p.credits_per_second) }) }}</span></p>
        <template v-if="canManage"><p v-if="agent.payer">{{ t('market.setup.payerAccount', { name: agent.payer.name }) }}</p>
          <NButton v-else-if="setup.can_bind_payer" size="small" :disabled="busy" @click="bindSelf">{{ t('market.setup.confirmSelfPay') }}</NButton></template>
      </section>
      <div class="setup-status-bar">
        <span class="wf-status-pill" :class="setup.conversation_model.available ? 'is-success' : 'is-warning'">
          <span class="wf-status-dot" />
          {{ t('market.setup.conversationModel', { status: setup.conversation_model.available ? t('market.setup.status.available') : t('market.setup.status.pendingConfig') }) }}
        </span>
        <span class="wf-status-pill" :class="setup.task_model.available ? 'is-success' : 'is-warning'">
          <span class="wf-status-dot" />
          {{ t('market.setup.taskModel', { status: setup.task_model.available ? t('market.setup.status.available') : t('market.setup.status.pendingConfig') }) }}
        </span>
        <span class="wf-status-pill" :class="setup.access_allowed ? 'is-info' : ''">
          <span class="wf-status-dot" />
          {{ setup.access_allowed ? t('market.setup.accessAllowed') : t('market.setup.accessDenied') }}
        </span>
      </div>

      <NAlert v-if="agent.template_origin" type="info">{{ t('market.setup.templateOriginNote') }}</NAlert>

      <div v-if="setup.packages.length" class="setup-list">
        <article v-for="p in setup.packages" :key="p.id" class="setup-card" :class="{ passed: !issues.some(i => i.package_id === p.id) }">
          <div class="setup-card-head">
            <strong>{{ p.name }}</strong>
            <span class="wf-status-pill" :class="issues.some(i => i.package_id === p.id) ? 'is-warning' : 'is-success'">
              <span class="wf-status-dot" />
              {{ issues.some(i => i.package_id === p.id) ? t('market.setup.packageNeedsSetup') : t('market.setup.packageReady') }}
            </span>
          </div>
          <p v-if="p.description" class="field-note">{{ p.description }}</p>
          <p v-for="issue in issues.filter(i => i.package_id === p.id)" :key="issue.resource_id" class="setup-issue">
            {{ statusLabel(issue.code) }}
          </p>
        </article>
      </div>

      <article v-for="d in definitions" :key="d.plugin.id" class="setup-card">
        <h4 class="setup-sub-title">{{ d.plugin.name }}</h4>
        <PlatformPluginAccount
          :employee-id="agent.id"
          :plugin="d.plugin"
          :version-id="d.version"
          :can-manage="canManage"
          @account="() => load()"
          @dirty="v => accountDirty[d.plugin.id] = v"
          @busy="v => accountBusy[d.plugin.id] = v"
        />
      </article>

      <div v-if="setup.examples.length" class="setup-examples">
        <h3 class="setup-sub-heading">{{ t('market.setup.examplesHeading') }}</h3>
        <article v-for="ex in setup.examples" :key="ex.key" class="setup-card">
          <div class="setup-card-head">
            <strong>{{ ex.title }}</strong>
            <NButton
              size="tiny"
              type="primary"
              secondary
              :disabled="!canTry(ex)"
              @click="tryTask(ex)"
            >
              {{ t('market.setup.tryInChat') }}
            </NButton>
          </div>
          <p class="field-note">{{ ex.text }}</p>
        </article>
      </div>
    </template>

    <div v-if="canManageTemplates" class="setup-reuse-box">
      <div class="setup-card-head">
        <div>
          <h3 class="setup-sub-heading" style="margin: 0 0 4px 0;">{{ t('market.setup.reuseHeading') }}</h3>
          <p class="field-note">{{ t('market.setup.reuseNote') }}</p>
        </div>
        <NButton size="small" secondary :loading="busy" @click="saveAs">{{ t('market.setup.saveAsTemplate') }}</NButton>
      </div>
    </div>
  </section>
</template>

<style scoped>
@import '../components/workforce/workforce-shared.css';

.setup-panel {
  margin-top: 20px;
  padding-top: 18px;
  border-top: 1px solid var(--id-border-subtle);
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.setup-header h3 {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--id-text-primary);
}

.setup-status-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.setup-list,
.setup-examples {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.setup-card {
  background: var(--id-bg-subtle);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.setup-card.passed {
  border-color: var(--id-status-success-border);
}

.setup-card-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.setup-card-head strong {
  font-size: 13px;
  color: var(--id-text-primary);
}

.setup-sub-title {
  margin: 0 0 4px 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--id-text-primary);
}

.setup-sub-heading {
  margin: 4px 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--id-text-primary);
}

.setup-issue {
  margin: 0;
  font-size: 12px;
  color: var(--id-status-warning);
}

.setup-reuse-box {
  background: var(--id-bg-surface);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-lg);
  padding: 14px;
}
</style>
