<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue';
import { NAlert, NButton, NDrawer, NDrawerContent, NSkeleton } from 'naive-ui';
import { platformRequest } from '../api/platform';

const props = defineProps<{ workspaceId: string; workspaceName: string; canManage: boolean }>();
const emit = defineEmits<{close: []}>();
type LinkState = { enabled: boolean; version: number; hint?: string; last_used_at?: string };
type Action = 'create' | 'reveal' | 'rotate' | 'delete';
const state = ref<LinkState>(), busy = ref(true), error = ref(''), notice = ref('');
const confirm = ref<'rotate'|'delete'>(), manualCopy = ref('');
const controller = new AbortController();
const path = '/workspaces/' + encodeURIComponent(props.workspaceId) + '/mcp-link';
function message(e: unknown) { return e instanceof Error ? e.message : '链接操作失败'; }
async function load() {
  busy.value = true;
  try {
    state.value = await platformRequest<LinkState>(path, { signal: controller.signal });
  } catch (e) { if (!controller.signal.aborted) error.value = message(e); }
  finally { busy.value = false; }
}
async function act(action: Action) {
  if (!state.value || busy.value) return;
  const version = state.value.version;
  busy.value = true; error.value = ''; notice.value = ''; manualCopy.value = ''; confirm.value = undefined;
  const method = action === 'create' ? 'PUT' : action === 'delete' ? 'DELETE' : 'POST';
  const suffix = action === 'reveal' || action === 'rotate' ? '/' + action : '';
  try {
    const result = await platformRequest<LinkState & {url?: string}>(path + suffix, {method, body: JSON.stringify({version}), signal: controller.signal});
    if (controller.signal.aborted) return;
    const {url, ...status} = result;
    state.value = status;
    if (action === 'reveal' && url) {
      try { await navigator.clipboard.writeText(url); notice.value = '链接已复制'; }
      catch { manualCopy.value = url; notice.value = '请选中并复制下方链接'; }
    } else { notice.value = action === 'delete' ? '链接已删除' : action === 'rotate' ? '新链接已生成，旧链接已失效' : '链接已生成'; }
  } catch (e) {
    if (controller.signal.aborted) return;
    error.value = message(e); await load();
  } finally { busy.value = false; }
}
onMounted(() => { if (props.canManage) void load(); else busy.value = false; });
onUnmounted(() => { controller.abort(); manualCopy.value = ''; });
</script>
<template>
  <NDrawer :show="true" :width="'min(460px, 100vw)'" placement="right" @update:show="show => { if (!show) emit('close') }">
    <NDrawerContent title="工作区 MCP 接入" closable>
      <div class="mcp-details">
        <div class="workspace-name">{{ workspaceName }} <span v-if="state" class="status" :class="{active: state.enabled}">{{ state.enabled ? '已启用' : '未启用' }}</span></div>
        <NAlert type="warning" title="此链接拥有工作区全部权限">
          持有链接的 Agent 可以配置员工、上传技能和插件、发起对话并操作任务。请仅将链接交给可信客户端。
        </NAlert>
        <p v-if="!canManage">请联系本工作区所有者或管理员获取链接。</p>
        <template v-else>
          <NAlert v-if="error" type="error" role="alert">{{ error }} <NButton v-if="!state" text @click="error = ''; load()">重试</NButton></NAlert>
          <NSkeleton v-if="busy && !state" text :repeat="3" />
          <template v-if="state">
            <section><h3>MCP 链接</h3>
              <p>在 Harness 或 Agent 中添加远程 MCP 服务，粘贴链接即可连接。</p>
              <div v-if="state.enabled" class="link-field">
                <code>/mcp/workspace/••••••{{ state.hint }}</code>
                <NButton type="primary" :disabled="busy" @click="act('reveal')">复制链接</NButton>
              </div>
              <NButton v-else type="primary" :disabled="busy" @click="act('create')">生成 MCP 链接</NButton>
              <input v-if="manualCopy" aria-label="手动复制 MCP 链接" readonly :value="manualCopy" @focus="($event.target as HTMLInputElement).select()" />
              <p role="status">{{ notice }}</p>
            </section>
            <dl><div><dt>适用范围</dt><dd>{{ workspaceName }}</dd></div><div><dt>有效期</dt><dd>永久有效</dd></div>
              <div v-if="state.last_used_at"><dt>最近使用</dt><dd>{{ new Date(state.last_used_at).toLocaleString() }}</dd></div></dl>
            <section v-if="state.enabled">
              <h3>链接管理</h3>
              <p>重建或删除后，使用旧链接的客户端将立即失去访问权限。</p>
              <div v-if="!confirm" class="buttons"><NButton :disabled="busy" @click="confirm = 'rotate'">重建链接</NButton><NButton type="error" secondary :disabled="busy" @click="confirm = 'delete'">删除链接</NButton></div>
              <div v-else class="buttons" role="group" aria-label="确认链接操作"><NButton type="error" @click="act(confirm)">{{ confirm === 'rotate' ? '确认重建' : '确认删除' }}</NButton><NButton @click="confirm = undefined">取消</NButton></div>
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
