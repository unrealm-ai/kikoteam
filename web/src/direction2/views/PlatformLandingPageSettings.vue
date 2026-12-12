<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { NAlert, NButton, NCheckbox, NForm, NFormItem, NInput, NModal } from 'naive-ui';
import { platformSettings, type LandingPageSettings } from '../api/platform-settings';
import { useVersionedPlatformSettings } from '../composables/useVersionedPlatformSettings';
import { listSeparator, t } from '../i18n';

type Draft = Pick<LandingPageSettings, 'enabled' | 'serve_at_root' | 'path_suffix' | 'html'>;

const MAX_SUFFIX_LENGTH = 128;
const MAX_HTML_BYTES = 2 * 1024 * 1024;
const SEGMENT_PATTERN = /^[a-z0-9][a-z0-9_-]*$/;
const RESERVED_SEGMENTS = new Set([
  'angel', 'api', 'assets', 'blog', 'brand', 'channel-logos', 'content-assets', 'directory-guides', 'docs',
  'employee-avatars', 'en', 'healthz', 'invite', 'livez', 'login', 'mcp', 'model-proxy', 'r',
  'readyz', 'register', 'status', 'tasks', 'templates', 'webhooks',
]);
const RESERVED_EXAMPLES = ['api', 'assets', 'login', 'register', 'tasks', 'r', 'invite'] as const;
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
    return { value: '', error: t('settings.landing.errorSuffixFormatUrl') };
  }
  const normalized = lower.replace(/^\/+|\/+$/g, '');
  if (!normalized) {
    return { value: '', error: t('settings.landing.errorSuffixRoot') };
  }
  if (normalized.length > MAX_SUFFIX_LENGTH) {
    return { value: '', error: t('settings.landing.errorSuffixTooLong') };
  }
  const segments = normalized.split('/');
  const first = segments[0];
  if (!first || segments.some(seg => !SEGMENT_PATTERN.test(seg))) {
    return { value: '', error: t('settings.landing.errorSuffixChars') };
  }
  if (RESERVED_SEGMENTS.has(first)) {
    return { value: '', error: t('settings.landing.errorSuffixReserved') };
  }
  return { value: normalized };
}

function validate(d: Draft): string | undefined {
  const suffix = normalizeSuffix(d.path_suffix);
  if (suffix.error) return suffix.error;
  if (d.html.includes('\0')) return t('settings.landing.errorHtmlNullByte');
  if (htmlBytes(d.html) > MAX_HTML_BYTES) return t('settings.landing.errorHtmlTooLarge');
  if (d.enabled) {
    if (!suffix.value) return t('settings.landing.errorEnableNeedSuffix');
    if (!d.html.trim()) return t('settings.landing.errorEnableNeedHtml');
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
    errors: () => ({
      invalid_landing_page_suffix: t('settings.landing.errorApiInvalidSuffix'),
      reserved_landing_page_suffix: t('settings.landing.errorSuffixReserved'),
      invalid_landing_page_html: t('settings.landing.errorApiInvalidHtml'),
      landing_page_html_too_large: t('settings.landing.errorHtmlTooLarge'),
      landing_page_incomplete: t('settings.landing.errorApiIncomplete'),
    }),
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
    fileError.value = t('settings.landing.errorFileTooLarge', { name: file.name, size: formatBytes(file.size) });
    return;
  }
  try {
    const text = await file.text();
    const bytes = htmlBytes(text);
    if (bytes > MAX_HTML_BYTES) {
      fileError.value = t('settings.landing.errorFileEncodedTooLarge', { name: file.name, size: formatBytes(bytes) });
      return;
    }
    if (text.includes('\0')) {
      fileError.value = t('settings.landing.errorFileNullByte');
      return;
    }
    edit({ html: text });
    fileInfo.value = t('settings.landing.fileLoadedNotice', { name: file.name, size: formatBytes(bytes) });
  } catch {
    fileError.value = t('settings.landing.errorFileReadFailed');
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
  <section class="platform-settings-editor landing-settings-editor" :aria-label="t('settings.landing.title')">
    <header class="editor-card-head">
      <div class="editor-title-block">
        <h2>{{ t('settings.landing.title') }}</h2>
        <p class="editor-desc">{{ t('settings.landing.desc') }}</p>
      </div>
      <div v-if="snapshot || dirty" class="editor-meta-pills">
        <span v-if="snapshot" class="mono-pill tabular-num">{{ t('settings.shared.versionLabel', { version: snapshot.version }) }}</span>
        <span v-if="snapshot" class="status-pill" :class="snapshot.enabled ? 'status-pill--success' : 'status-pill--muted'">
          <span class="status-dot" :class="snapshot.enabled ? 'dot--success' : 'dot--muted'"></span>
          <span>{{ snapshot.enabled ? t('common.state.enabled') : t('common.state.inactive') }}</span>
        </span>
        <span v-if="snapshot?.enabled && snapshot?.serve_at_root" class="status-pill status-pill--info">
          <span class="status-dot dot--info"></span>
          <span>{{ t('settings.landing.rootActiveBadge') }}</span>
        </span>
        <span v-if="dirty" class="status-pill status-pill--warning">
          <span class="status-dot dot--warning"></span>
          <span>{{ t('settings.shared.unsaved') }}</span>
        </span>
      </div>
    </header>

    <NAlert v-if="error" type="error" role="alert">{{ error }}</NAlert>
    <NAlert v-if="fileError" type="error" role="alert">{{ fileError }}</NAlert>
    <NAlert v-if="notice" type="success" role="status">{{ notice }}</NAlert>
    <NAlert v-if="fileInfo" type="info" role="status">{{ fileInfo }}</NAlert>

    <div v-if="!draft && busy === 'read'" class="editor-loading-state">
      <span>{{ t('settings.landing.loading') }}</span>
    </div>
    <div v-else-if="!draft" class="editor-loading-state">
      <span>{{ t('settings.landing.notLoaded') }}</span>
      <NButton size="small" @click="load()">{{ t('common.action.reload') }}</NButton>
    </div>

    <NForm v-if="draft" :disabled="Boolean(busy)" label-placement="top" class="editor-form-stack" @submit.prevent="save()">
      <div class="editor-subpanel">
        <div class="setting-toggle-box">
          <NCheckbox :checked="draft.enabled" aria-describedby="landing-page-toggle-help" @update:checked="editEnabled">
            {{ t('settings.landing.enableLabel') }}
          </NCheckbox>
          <p id="landing-page-toggle-help" class="setting-toggle-help">
            {{ t('settings.landing.enableHelp') }}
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
            {{ t('settings.landing.serveAtRootLabel') }}
          </NCheckbox>
          <p id="landing-page-root-help" class="setting-toggle-help">
            {{ t('settings.landing.rootHelp1') }}<code>{{ displayOrigin || 'https://kikoteam.com' }}/</code>{{ t('settings.landing.rootHelp2') }}<code>invitation_token</code>{{ t('settings.landing.rootHelp3') }}<code>/login</code>{{ t('settings.landing.rootHelp4') }}<code>/register</code>{{ t('settings.landing.rootHelp5') }}<code>/</code>{{ t('settings.landing.rootHelp6') }}
          </p>
        </div>

        <NFormItem :label="t('settings.landing.suffixLabel')" for="platform-landing-suffix" style="margin-top: 10px;">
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
          {{ t('settings.landing.suffixHelp1') }}<code>landing</code>{{ t('settings.landing.suffixHelp2') }}<code>{{ displayOrigin || 'https://kikoteam.com' }}/landing</code>{{ t('settings.landing.suffixHelp3') }}<code>promo/2026</code>{{ t('settings.landing.suffixHelp4') }}<code>/</code>{{ t('settings.landing.suffixHelp5') }}<template v-for="(seg, idx) in RESERVED_EXAMPLES" :key="seg"><template v-if="idx > 0">{{ listSeparator() }}</template><code>{{ seg }}</code></template>{{ t('settings.landing.suffixHelp6') }}
        </p>

        <div v-if="previewUrl || liveUrl" class="invite-link-box landing-url-box">
          <div class="landing-url-row">
            <span class="landing-url-label">{{ dirty ? t('settings.landing.urlPreviewLabel') : (snapshot?.enabled ? t('settings.landing.urlLiveLabel') : t('settings.landing.urlSavedInactiveLabel')) }}</span>
            <code class="landing-url-value">{{ previewUrl || liveUrl }}</code>
          </div>
          <div class="landing-url-actions">
            <NButton v-if="previewUrl || liveUrl" size="tiny" secondary type="default" @click="copyUrl(previewUrl || liveUrl)">
              {{ copied ? t('common.action.copied') : t('settings.landing.copyUrl') }}
            </NButton>
            <a v-if="liveUrl && !dirty" :href="liveUrl" target="_blank" rel="noopener noreferrer" class="landing-open-link">
              {{ t('settings.landing.openNewTab') }}
            </a>
            <span v-else-if="draft.enabled && dirty" class="setting-toggle-help">{{ t('settings.landing.effectiveImmediately') }}</span>
          </div>
        </div>
      </div>

      <div class="editor-subpanel">
        <div class="landing-html-toolbar">
          <div class="landing-html-title">
            <label for="platform-landing-html" class="landing-html-label">{{ t('settings.landing.htmlLabel') }}</label>
            <span class="mono-pill tabular-num">{{ formatBytes(currentHtmlBytes) }} / 2 MB</span>
          </div>
          <div class="landing-html-actions">
            <input
              ref="fileInput"
              type="file"
              accept=".html,.htm,text/html"
              class="sr-only-file-input"
              :aria-label="t('settings.landing.uploadAria')"
              @change="onFileSelected"
            />
            <NButton size="tiny" secondary :disabled="Boolean(busy)" @click="triggerFileUpload">{{ t('settings.landing.uploadButton') }}</NButton>
            <NButton size="tiny" secondary :disabled="Boolean(busy) || !draft.html.trim()" @click="previewOpen = true">{{ t('settings.landing.previewButton') }}</NButton>
            <NButton v-if="draft.html" size="tiny" quaternary :disabled="Boolean(busy)" @click="clearHtml">{{ t('common.action.clear') }}</NButton>
          </div>
        </div>
        <NInput
          type="textarea"
          :value="draft.html"
          :input-props="{ id: 'platform-landing-html', spellcheck: false }"
          :autosize="{ minRows: 12, maxRows: 24 }"
          class="landing-html-textarea"
          :placeholder="t('settings.landing.htmlPlaceholder')"
          @update:value="editHtml"
        />
        <p class="setting-toggle-help">
          {{ t('settings.landing.htmlHelp1') }}<code>.html</code>{{ t('settings.landing.htmlHelp2') }}
        </p>
      </div>

      <footer class="editor-footer">
        <NButton size="small" secondary :loading="busy === 'read'" @click="load(dirty)">{{ t('settings.shared.reloadLatest') }}</NButton>
        <div class="editor-footer-primary">
          <NButton size="small" :disabled="!dirty || conflict" :loading="busy === 'write'" type="primary" attr-type="submit">
            {{ t('settings.landing.saveButton') }}
          </NButton>
        </div>
      </footer>
    </NForm>

    <NModal
      v-model:show="previewOpen"
      preset="card"
      :title="t('settings.landing.previewModalTitle')"
      style="width: min(1100px, 94vw)"
      :bordered="false"
    >
      <div class="landing-preview-shell">
        <p class="setting-toggle-help">
          {{ t('settings.landing.previewHelp') }}
        </p>
        <iframe
          v-if="previewOpen && draft"
          class="landing-preview-frame"
          :title="t('settings.landing.previewFrameTitle')"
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
