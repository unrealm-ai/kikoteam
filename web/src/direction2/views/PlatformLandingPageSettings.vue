<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { NAlert, NButton, NCheckbox, NForm, NFormItem, NInput, NModal } from 'naive-ui';
import { platformSettings, type LandingPageSettings } from '../api/platform-settings';
import { useVersionedPlatformSettings } from '../composables/useVersionedPlatformSettings';

type Draft = Pick<LandingPageSettings, 'enabled' | 'serve_at_root' | 'path_suffix' | 'html'>;

const MAX_SUFFIX_LENGTH = 128;
const MAX_HTML_BYTES = 2 * 1024 * 1024;
const SEGMENT_PATTERN = /^[a-z0-9][a-z0-9_-]*$/;
const RESERVED_SEGMENTS = new Set([
  'api', 'assets', 'brand', 'channel-logos', 'directory-guides', 'employee-avatars',
  'healthz', 'invite', 'livez', 'login', 'mcp', 'model-proxy', 'r', 'readyz', 'register', 'status', 'tasks', 'webhooks',
]);
const encoder = new TextEncoder();

function htmlBytes(text: string): number {
  return encoder.encode(text).length;
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function normalizeSuffix(raw: string): { value: string; error?: string } {
  const trimmedRaw = raw.trim();
  if (!trimmedRaw) return { value: '' };
  const lower = trimmedRaw.toLowerCase();
  if (lower.startsWith('http://') || lower.startsWith('https://') || /[?#\\]/.test(trimmedRaw)) {
    return { value: '', error: '路径后缀只需填写域名后的路径部分，例如 landing，不能包含协议、参数或反斜杠。' };
  }
  const normalized = lower.replace(/^\/+|\/+$/g, '');
  if (!normalized) {
    return { value: '', error: '不能将根路径 / 配置为落地页后缀，请填写具体路径，例如 landing。' };
  }
  if (normalized.length > MAX_SUFFIX_LENGTH) {
    return { value: '', error: '落地页路径后缀不能超过 128 个字符。' };
  }
  const segments = normalized.split('/');
  const first = segments[0];
  if (!first || segments.some(seg => !SEGMENT_PATTERN.test(seg))) {
    return { value: '', error: '路径后缀仅支持字母、数字、连字符（-）、下划线（_）及单斜杠（/），且不支持文件扩展名。' };
  }
  if (RESERVED_SEGMENTS.has(first)) {
    return { value: '', error: '该路径前缀为系统保留路径，请更换其他后缀。' };
  }
  return { value: normalized };
}

function validate(d: Draft): string | undefined {
  const suffix = normalizeSuffix(d.path_suffix);
  if (suffix.error) return suffix.error;
  if (d.html.includes('\0')) return 'HTML 内容不能包含空字节。';
  if (htmlBytes(d.html) > MAX_HTML_BYTES) return '落地页 HTML 内容不能超过 2 MB。';
  if (d.enabled) {
    if (!suffix.value) return '启用落地页前，请先填写访问路径后缀（例如 landing）。';
    if (!d.html.trim()) return '启用落地页前，请先填写或上传 HTML 内容。';
  }
  return undefined;
}

const { snapshot, draft, busy, error, notice, conflict, dirty, edit, load, save, discard } =
  useVersionedPlatformSettings<LandingPageSettings, Draft>({
    read: platformSettings.landingPage,
    write: (d, current, signal) => {
      const normalized = normalizeSuffix(d.path_suffix);
      return platformSettings.saveLandingPage({
        expected_version: current.version,
        enabled: d.enabled,
        serve_at_root: d.serve_at_root,
        path_suffix: normalized.value,
        html: d.html.trim() ? d.html : '',
      }, signal);
    },
    toDraft: s => ({ enabled: s.enabled, serve_at_root: s.serve_at_root, path_suffix: s.path_suffix, html: s.html }),
    validate,
    errors: {
      invalid_landing_page_suffix: '路径后缀格式无效，仅支持字母、数字、连字符、下划线与单斜杠，且不能为根路径 /。',
      reserved_landing_page_suffix: '该路径前缀为系统保留路径，请更换其他后缀。',
      invalid_landing_page_html: 'HTML 内容必须是有效的 UTF-8 文本，且不能包含空字节。',
      landing_page_html_too_large: '落地页 HTML 内容不能超过 2 MB。',
      landing_page_incomplete: '启用落地页前，请同时填写有效的路径后缀和 HTML 内容。',
    },
  });

const fileInput = ref<HTMLInputElement>();
const fileError = ref('');
const fileInfo = ref('');
const previewOpen = ref(false);
const copied = ref(false);
let copyTimer: ReturnType<typeof setTimeout> | undefined;

const displayOrigin = computed(() => {
  const raw = snapshot.value?.public_origin || (typeof window !== 'undefined' ? window.location.origin : '');
  return raw.replace(/\/+$/, '');
});
const parsedSuffix = computed(() => normalizeSuffix(draft.value?.path_suffix || ''));
const previewUrl = computed(() => (displayOrigin.value && parsedSuffix.value.value ? `${displayOrigin.value}/${parsedSuffix.value.value}` : ''));
const liveUrl = computed(() => {
  const s = snapshot.value;
  if (!s?.enabled || !s.path_suffix) return '';
  return s.url || (displayOrigin.value ? `${displayOrigin.value}/${s.path_suffix}` : `/${s.path_suffix}`);
});
const currentHtmlBytes = computed(() => htmlBytes(draft.value?.html || ''));

function editEnabled(enabled: boolean) {
  fileError.value = '';
  edit({ enabled });
}
function editServeAtRoot(serve_at_root: boolean) {
  fileError.value = '';
  edit({ serve_at_root });
}
function editSuffix(path_suffix: string) {
  fileError.value = '';
  edit({ path_suffix });
}
function editHtml(html: string) {
  fileError.value = '';
  fileInfo.value = '';
  edit({ html });
}
function triggerFileUpload() {
  if (busy.value) return;
  fileInput.value?.click();
}
async function onFileSelected(event: Event) {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = '';
  if (!file || busy.value) return;
  fileError.value = '';
  if (file.size > MAX_HTML_BYTES) {
    fileError.value = `所选文件 ${file.name} 大小为 ${formatBytes(file.size)}，超过 2 MB 上限。`;
    return;
  }
  try {
    const text = await file.text();
    const bytes = htmlBytes(text);
    if (bytes > MAX_HTML_BYTES) {
      fileError.value = `所选文件 ${file.name} 编码后大小为 ${formatBytes(bytes)}，超过 2 MB 上限。`;
      return;
    }
    if (text.includes('\0')) {
      fileError.value = '所选文件包含二进制空字节，请上传有效的 UTF-8 HTML 文本文件。';
      return;
    }
    edit({ html: text });
    fileInfo.value = `已载入 ${file.name}（${formatBytes(bytes)}），请点击保存后生效。`;
  } catch {
    fileError.value = '读取 HTML 文件失败，请重试。';
  }
}
function clearHtml() {
  if (busy.value) return;
  fileError.value = '';
  fileInfo.value = '';
  edit({ html: '' });
}
async function copyUrl(url: string) {
  if (!url || typeof navigator === 'undefined' || !navigator.clipboard?.writeText) return;
  try {
    await navigator.clipboard.writeText(url);
    copied.value = true;
    clearTimeout(copyTimer);
    copyTimer = setTimeout(() => { copied.value = false; }, 2500);
  } catch { /* ignore clipboard denial */ }
}

onMounted(() => void load());
onUnmounted(() => clearTimeout(copyTimer));
defineExpose({ dirty, save, discard });
</script>

<template>
  <section class="platform-settings-editor landing-settings-editor" aria-label="落地页配置">
    <header class="editor-card-head">
      <div class="editor-title-block">
        <h2>落地页配置</h2>
        <p class="editor-desc">配置自定义 HTML 落地页及其访问路径后缀。开启后访客可通过平台域名加后缀直接访问，也可选择让未登录访客打开主域名 / 时直接展示落地页。</p>
      </div>
      <div v-if="snapshot || dirty" class="editor-meta-pills">
        <span v-if="snapshot" class="mono-pill tabular-num">版本 {{ snapshot.version }}</span>
        <span v-if="snapshot" class="status-pill" :class="snapshot.enabled ? 'status-pill--success' : 'status-pill--muted'">
          <span class="status-dot" :class="snapshot.enabled ? 'dot--success' : 'dot--muted'"></span>
          <span>{{ snapshot.enabled ? '已启用' : '未启用' }}</span>
        </span>
        <span v-if="snapshot?.enabled && snapshot?.serve_at_root" class="status-pill status-pill--info">
          <span class="status-dot dot--info"></span>
          <span>主域名生效</span>
        </span>
        <span v-if="dirty" class="status-pill status-pill--warning">
          <span class="status-dot dot--warning"></span>
          <span>未保存</span>
        </span>
      </div>
    </header>

    <NAlert v-if="error" type="error" role="alert">{{ error }}</NAlert>
    <NAlert v-if="fileError" type="error" role="alert">{{ fileError }}</NAlert>
    <NAlert v-if="notice" type="success" role="status">{{ notice }}</NAlert>
    <NAlert v-if="fileInfo" type="info" role="status">{{ fileInfo }}</NAlert>

    <div v-if="!draft && busy === 'read'" class="editor-loading-state">
      <span>正在读取落地页配置…</span>
    </div>
    <div v-else-if="!draft" class="editor-loading-state">
      <span>尚未加载落地页配置</span>
      <NButton size="small" @click="load()">重新读取</NButton>
    </div>

    <NForm v-if="draft" :disabled="Boolean(busy)" label-placement="top" class="editor-form-stack" @submit.prevent="save()">
      <div class="editor-subpanel">
        <div class="setting-toggle-box">
          <NCheckbox :checked="draft.enabled" aria-describedby="landing-page-toggle-help" @update:checked="editEnabled">
            启用自定义落地页
          </NCheckbox>
          <p id="landing-page-toggle-help" class="setting-toggle-help">
            开启后，任意访客无需登录即可直接打开配置的落地页地址；关闭后保留当前后缀与 HTML 草稿，原地址恢复默认行为。落地页与 KIKO 工作台共享同一域名，请仅配置受信任的 HTML 内容。
          </p>
        </div>

        <div class="setting-toggle-box" style="margin-top: 10px;">
          <NCheckbox
            :checked="draft.serve_at_root"
            :disabled="!draft.enabled"
            :aria-disabled="!draft.enabled"
            aria-describedby="landing-page-root-help"
            @update:checked="editServeAtRoot"
          >
            未登录访问主域名 / 时展示此落地页
          </NCheckbox>
          <p id="landing-page-root-help" class="setting-toggle-help">
            开启后，未登录访客打开主域名 <code>{{ displayOrigin || 'https://kikoteam.com' }}/</code> 将直接看到此落地页；已登录（含注册完成后）用户打开主域名直接进入工作区，带 <code>invitation_token</code> 的邀请链接不受影响。请将落地页内的登录、注册按钮分别指向 <code>/login</code> 和 <code>/register</code>（勿指向 <code>/</code>），原后缀地址仍保留可直接访问。
          </p>
        </div>

        <NFormItem label="访问路径后缀" for="platform-landing-suffix" style="margin-top: 10px;">
          <NInput
            :value="draft.path_suffix"
            :input-props="{ id: 'platform-landing-suffix', autocomplete: 'off', spellcheck: false }"
            placeholder="landing"
            :maxlength="MAX_SUFFIX_LENGTH"
            @update:value="editSuffix"
          >
            <template v-if="displayOrigin" #prefix>
              <span class="landing-origin-prefix">{{ displayOrigin }}/</span>
            </template>
          </NInput>
        </NFormItem>
        <p class="setting-toggle-help">
          例如填写 <code>landing</code>，落地页地址即为 <code>{{ displayOrigin || 'https://kikoteam.com' }}/landing</code>；也支持多级子路径（如 <code>promo/2026</code>）。仅支持小写字母、数字、连字符、下划线和单斜杠，不能使用根路径 <code>/</code>、文件扩展名或系统保留前缀（<code>api</code>、<code>assets</code>、<code>login</code>、<code>register</code>、<code>tasks</code>、<code>r</code>、<code>invite</code> 等）。
        </p>

        <div v-if="previewUrl || liveUrl" class="invite-link-box landing-url-box">
          <div class="landing-url-row">
            <span class="landing-url-label">{{ dirty ? '保存后地址预览' : (snapshot?.enabled ? '当前生效地址' : '已保存地址（未启用）') }}</span>
            <code class="landing-url-value">{{ previewUrl || liveUrl }}</code>
          </div>
          <div class="landing-url-actions">
            <NButton v-if="previewUrl || liveUrl" size="tiny" secondary type="default" @click="copyUrl(previewUrl || liveUrl)">
              {{ copied ? '已复制' : '复制地址' }}
            </NButton>
            <a v-if="liveUrl && !dirty" :href="liveUrl" target="_blank" rel="noopener noreferrer" class="landing-open-link">
              新窗口访问
            </a>
            <span v-else-if="draft.enabled && dirty" class="setting-toggle-help">保存后立即生效</span>
          </div>
        </div>
      </div>

      <div class="editor-subpanel">
        <div class="landing-html-toolbar">
          <div class="landing-html-title">
            <label for="platform-landing-html" class="landing-html-label">落地页 HTML 内容</label>
            <span class="mono-pill tabular-num">{{ formatBytes(currentHtmlBytes) }} / 2 MB</span>
          </div>
          <div class="landing-html-actions">
            <input
              ref="fileInput"
              type="file"
              accept=".html,.htm,text/html"
              class="sr-only-file-input"
              aria-label="选择本地 HTML 文件"
              @change="onFileSelected"
            />
            <NButton size="tiny" secondary :disabled="Boolean(busy)" @click="triggerFileUpload">上传 HTML 文件</NButton>
            <NButton size="tiny" secondary :disabled="Boolean(busy) || !draft.html.trim()" @click="previewOpen = true">预览效果</NButton>
            <NButton v-if="draft.html" size="tiny" quaternary :disabled="Boolean(busy)" @click="clearHtml">清空</NButton>
          </div>
        </div>
        <NInput
          type="textarea"
          :value="draft.html"
          :input-props="{ id: 'platform-landing-html', spellcheck: false }"
          :autosize="{ minRows: 12, maxRows: 24 }"
          class="landing-html-textarea"
          placeholder="<!doctype html>&#10;<html lang=&quot;zh-CN&quot;>&#10;<head>&#10;  <meta charset=&quot;utf-8&quot;>&#10;  <title>KIKO</title>&#10;</head>&#10;<body>&#10;  ...&#10;</body>&#10;</html>"
          @update:value="editHtml"
        />
        <p class="setting-toggle-help">
          支持直接粘贴或编辑完整单页 HTML（可内联 CSS/JS），或通过上方按钮导入本地 <code>.html</code> 文件。单页上限 2 MB。
        </p>
      </div>

      <footer class="editor-footer">
        <NButton size="small" secondary :loading="busy === 'read'" @click="load(dirty)">读取最新版本</NButton>
        <div class="editor-footer-primary">
          <NButton size="small" :disabled="!dirty || conflict" :loading="busy === 'write'" type="primary" attr-type="submit">
            保存落地页设置
          </NButton>
        </div>
      </footer>
    </NForm>

    <NModal
      v-model:show="previewOpen"
      preset="card"
      title="落地页预览（隔离沙箱）"
      style="width: min(1100px, 94vw)"
      :bordered="false"
    >
      <div class="landing-preview-shell">
        <p class="setting-toggle-help">
          预览运行在独立沙箱中，不携带当前登录态；保存并启用后请通过实际地址核对最终效果。
        </p>
        <iframe
          v-if="previewOpen && draft"
          class="landing-preview-frame"
          title="落地页 HTML 预览"
          :srcdoc="draft.html"
          sandbox="allow-scripts"
          referrerpolicy="no-referrer"
        />
      </div>
    </NModal>
  </section>
</template>

<style scoped src="../components/workspace-settings-shared.css"></style>
<style scoped>
.landing-settings-editor {
  max-width: 920px;
}
.landing-origin-prefix {
  font-family: var(--id-font-mono);
  font-size: 12px;
  color: var(--id-text-muted);
  user-select: none;
}
.landing-url-box {
  margin-top: 10px;
}
.landing-url-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.landing-url-label {
  font-size: 12px;
  font-weight: 500;
  color: var(--id-text-secondary);
}
.landing-url-value {
  font-family: var(--id-font-mono);
  font-size: 12px;
  color: var(--id-text-primary);
  word-break: break-all;
}
.landing-url-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}
.landing-open-link {
  font-size: 12px;
  font-weight: 500;
  color: var(--id-accent-primary);
  text-decoration: none;
}
.landing-open-link:hover {
  text-decoration: underline;
}
.landing-html-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px 12px;
  margin-bottom: 8px;
}
.landing-html-title {
  display: flex;
  align-items: center;
  gap: 8px;
}
.landing-html-label {
  font-size: 13px;
  font-weight: 500;
  color: var(--id-text-primary);
}
.landing-html-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}
.landing-html-textarea :deep(textarea) {
  font-family: var(--id-font-mono);
  font-size: 12px;
  line-height: 1.5;
}
.sr-only-file-input {
  position: absolute;
  width: 1px;
  height: 1px;
  padding: 0;
  margin: -1px;
  overflow: hidden;
  clip: rect(0, 0, 0, 0);
  white-space: nowrap;
  border: 0;
}
.landing-preview-shell {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.landing-preview-frame {
  width: 100%;
  height: min(70vh, 680px);
  border: 1px solid var(--id-border-subtle);
  border-radius: var(--id-radius-md);
  background: #ffffff;
}
</style>
