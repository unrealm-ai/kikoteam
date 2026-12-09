<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { NAlert, NButton, NDrawer, NDrawerContent, NSkeleton } from 'naive-ui';
import { platformRequest } from '../api/platform';
import { useI18n, type MessageKey } from '../i18n';

const { formatDateTime, t } = useI18n();
const props = defineProps<{ workspaceId: string; workspaceName: string; canManage: boolean }>();
const emit = defineEmits<{close: []}>();
type LinkState = { enabled: boolean; version: number; hint?: string; last_used_at?: string };
type Action = 'create' | 'reveal' | 'rotate' | 'delete';
const state = ref<LinkState>(), busy = ref(true);
const errorState = ref<{ key: MessageKey } | { raw: string } | null>(null);
const noticeKey = ref<MessageKey | ''>('');
const error = computed(() => !errorState.value ? '' : 'key' in errorState.value ? t(errorState.value.key) : errorState.value.raw);
const notice = computed(() => noticeKey.value ? t(noticeKey.value) : '');
const confirm = ref<'rotate'|'delete'>(), manualCopy = ref('');
const controller = new AbortController();
const path = '/workspaces/' + encodeURIComponent(props.workspaceId) + '/mcp-link';
function toErrorState(e: unknown): { key: MessageKey } | { raw: string } {
  return e instanceof Error ? { raw: e.message } : { key: 'chat.mcp.drawer.errorFallback' };
}
async function load() {
  busy.value = true;
  try {
    state.value = await platformRequest<LinkState>(path, { signal: controller.signal });
  } catch (e) { if (!controller.signal.aborted) errorState.value = toErrorState(e); }
  finally { busy.value = false; }
}
async function act(action: Action) {
  if (!state.value || busy.value) return;
  const version = state.value.version;
  busy.value = true; errorState.value = null; noticeKey.value = ''; manualCopy.value = ''; confirm.value = undefined;
  const method = action === 'create' ? 'PUT' : action === 'delete' ? 'DELETE' : 'POST';
  const suffix = action === 'reveal' || action === 'rotate' ? '/' + action : '';
  try {
    const result = await platformRequest<LinkState & {url?: string}>(path + suffix, {method, body: JSON.stringify({version}), signal: controller.signal});
    if (controller.signal.aborted) return;
    const {url, ...status} = result;
    state.value = status;
    if (action === 'reveal' && url) {
      try { await navigator.clipboard.writeText(url); noticeKey.value = 'chat.mcp.drawer.notice.copied'; }
      catch { manualCopy.value = url; noticeKey.value = 'chat.mcp.drawer.notice.manualCopy'; }
    } else {
      noticeKey.value = action === 'delete'
        ? 'chat.mcp.drawer.notice.deleted'
        : action === 'rotate'
          ? 'chat.mcp.drawer.notice.rotated'
          : 'chat.mcp.drawer.notice.created';
    }
  } catch (e) {
    if (controller.signal.aborted) return;
    errorState.value = toErrorState(e); await load();
  } finally { busy.value = false; }
}
onMounted(() => { if (props.canManage) void load(); else busy.value = false; });
onUnmounted(() => { controller.abort(); manualCopy.value = ''; });
</script>
<template>
  <NDrawer :show="true" :width="'min(460px, 100vw)'" placement="right" @update:show="show => { if (!show) emit('close') }">
    <NDrawerContent :title="t('chat.mcp.drawer.title')" closable>
      <div class="mcp-details">
        <div class="workspace-name">{{ workspaceName }} <span v-if="state" class="status" :class="{active: state.enabled}">{{ state.enabled ? t('common.state.enabled') : t('common.state.inactive') }}</span></div>
        <NAlert type="warning" :title="t('chat.mcp.drawer.warningTitle')">
          {{ t('chat.mcp.drawer.warningBody') }}
        </NAlert>
        <p v-if="!canManage">{{ t('chat.mcp.drawer.noPermission') }}</p>
        <template v-else>
          <NAlert v-if="error" type="error" role="alert">{{ error }} <NButton v-if="!state" text @click="errorState = null; load()">{{ t('common.action.retry') }}</NButton></NAlert>
          <NSkeleton v-if="busy && !state" text :repeat="3" />
          <template v-if="state">
            <section><h3>{{ t('chat.mcp.drawer.sectionLink') }}</h3>
              <p>{{ t('chat.mcp.drawer.sectionLinkDesc') }}</p>
              <div v-if="state.enabled" class="link-field">
                <code>/mcp/workspace/••••••{{ state.hint }}</code>
                <NButton type="primary" :disabled="busy" @click="act('reveal')">{{ t('chat.mcp.drawer.copyLink') }}</NButton>
              </div>
              <NButton v-else type="primary" :disabled="busy" @click="act('create')">{{ t('chat.mcp.drawer.createLink') }}</NButton>
              <input v-if="manualCopy" :aria-label="t('chat.mcp.drawer.manualCopyAria')" readonly :value="manualCopy" @focus="($event.target as HTMLInputElement).select()" />
              <p role="status">{{ notice }}</p>
            </section>
            <dl><div><dt>{{ t('chat.mcp.drawer.metaScope') }}</dt><dd>{{ workspaceName }}</dd></div><div><dt>{{ t('chat.mcp.drawer.metaExpiry') }}</dt><dd>{{ t('chat.mcp.drawer.metaExpiryPermanent') }}</dd></div>
              <div v-if="state.last_used_at"><dt>{{ t('chat.mcp.drawer.metaLastUsed') }}</dt><dd>{{ formatDateTime(state.last_used_at) }}</dd></div></dl>
            <section v-if="state.enabled">
              <h3>{{ t('chat.mcp.drawer.sectionManage') }}</h3>
              <p>{{ t('chat.mcp.drawer.sectionManageDesc') }}</p>
              <div v-if="!confirm" class="buttons"><NButton :disabled="busy" @click="confirm = 'rotate'">{{ t('chat.mcp.drawer.rotateLink') }}</NButton><NButton type="error" secondary :disabled="busy" @click="confirm = 'delete'">{{ t('chat.mcp.drawer.deleteLink') }}</NButton></div>
              <div v-else class="buttons" role="group" :aria-label="t('chat.mcp.drawer.confirmGroupAria')"><NButton type="error" @click="act(confirm)">{{ confirm === 'rotate' ? t('chat.mcp.drawer.confirmRotate') : t('chat.mcp.drawer.confirmDelete') }}</NButton><NButton @click="confirm = undefined">{{ t('common.action.cancel') }}</NButton></div>
            </section>
          </template>
        </template>
      </div>
    </NDrawerContent>
  </NDrawer>
</template>
<style scoped>
.mcp-details{display:grid;gap:24px;color:var(--id-text-primary,#292b30)}
.workspace-name,.link-field,.buttons,dl div{display:flex;align-items:center;gap:12px}
.workspace-name{font-size:17px;font-weight:650;overflow-wrap:anywhere;justify-content:space-between}
.status{flex:none;border-radius:20px;padding:3px 10px;background:#eee;font-size:12px}
.status.active{color:#146758;background:#e6f4eb}
h3{font-size:15px;margin:0 0 8px}p{line-height:1.65;color:#59616b;margin:0 0 12px}p:empty{display:none}
.link-field{padding:10px;background:#f4f5f7;border-radius:8px;justify-content:space-between}.link-field code{min-width:0;overflow-wrap:anywhere;font-size:12px}
dl{margin:0;padding:12px 0;border-block:1px solid #e6e6e3}dl div{justify-content:space-between;padding:6px 0}dt{color:#646a72}dd{margin:0}
input{width:100%;margin:8px 0}p[role=status]{color:#246552;margin-top:6px}
</style>
