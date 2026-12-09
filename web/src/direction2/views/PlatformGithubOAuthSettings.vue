<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { NAlert, NButton, NCheckbox, NForm, NFormItem, NInput, NTag } from 'naive-ui';
import { platformSettings, type GithubOAuthApp, type GithubOAuthWrite } from '../api/platform-settings';
import { useVersionedPlatformSettings } from '../composables/useVersionedPlatformSettings';
import { copyText } from '../utils/clipboard';
import { t } from '../i18n';

interface Draft {
  enabled: boolean;
  clientId: string;
  clientSecret: string;
  clearSecret: boolean;
}
function candidate(d: Draft, s: GithubOAuthApp): GithubOAuthWrite {
  const clientId = d.clientId.trim();
  return {
    expected_version: s.version,
    enabled: d.enabled,
    ...(clientId !== s.client_id ? { client_id: clientId } : {}),
    ...(d.clientSecret ? { client_secret: d.clientSecret } : {}),
    ...(d.clearSecret ? { clear_client_secret: true } : {}),
  };
}
const editor = useVersionedPlatformSettings<GithubOAuthApp, Draft>({
  read: platformSettings.github,
  write: (d, s, signal) => platformSettings.saveGithub(candidate(d, s), signal),
  toDraft: s => ({enabled: s.enabled, clientId: s.client_id, clientSecret: '', clearSecret: false}),
  validate(d, s) {
    if (d.clearSecret && (d.enabled || d.clientSecret)) return t('settings.github.errorClearRequiresDisable');
    if (d.enabled && d.clientId.trim() !== s.client_id && !d.clientSecret) return t('settings.github.errorSecretRequiredOnChange');
    if (d.enabled && (!d.clientId.trim() || !(d.clientSecret || s.has_client_secret))) return t('settings.github.errorIncompleteConfig');
    return undefined;
  },
  reviewRebase(previous, merged) {
    return previous.clientSecret && previous.clientId.trim() !== merged.clientId.trim()
      ? {draft: {...merged, clientSecret: ''}, notice: t('settings.github.noticeRebaseClientIdChanged')}
      : {draft: merged};
  },
  errors: () => ({
    invalid_oauth_app_config: t('settings.github.errorInvalidConfig'),
    oauth_app_client_secret_required: t('settings.github.errorSecretRequiredOnChange'),
  }),
});
const {snapshot, draft, busy, error, notice, conflict, dirty, edit, load, save, discard} = editor;
const clientIdChanged = computed(() => draft.value?.clientId.trim() !== snapshot.value?.client_id);
function editClientId(value: string) {
  const reset = value.trim() !== draft.value?.clientId.trim();
  edit({clientId: value, ...(reset ? {clientSecret: '', clearSecret: false} : {})});
}
const sourceLabel = computed(() => snapshot.value?.source === 'database' ? t('settings.shared.sourceDatabase')
  : t('common.state.unconfigured'));

const copyState = ref<'idle' | 'copied' | 'failed'>('idle');
let copyTimer: ReturnType<typeof setTimeout> | undefined;
async function copyRedirectUri() {
  const uri = snapshot.value?.redirect_uri || '';
  if (!uri) return;
  clearTimeout(copyTimer);
  const inputEl = document.querySelector<HTMLInputElement>('#platform-github-oauth-redirect');
  try {
    await copyText(uri, inputEl);
    copyState.value = 'copied';
  } catch {
    copyState.value = 'failed';
  }
  copyTimer = setTimeout(() => { copyState.value = 'idle'; }, 2400);
}
onMounted(() => void load());
onUnmounted(() => clearTimeout(copyTimer));
defineExpose({ dirty, save, discard });
</script>

<template>
  <section class="platform-settings-editor" :aria-label="t('settings.github.title')">
    <header class="editor-card-head">
      <div class="editor-title-block">
        <h2>{{ t('settings.github.title') }}</h2>
        <h3>{{ t('settings.github.subtitle') }}</h3>
        <p class="editor-desc">{{ t('settings.github.desc') }}</p>
      </div>
      <div v-if="snapshot || dirty" class="editor-meta-pills">
        <template v-if="snapshot">
          <NTag size="small">{{ sourceLabel }}</NTag>
          <span class="mono-pill tabular-num">{{ t('settings.shared.versionLabel', { version: snapshot.version }) }}</span>
        </template>
        <span v-if="dirty" class="status-pill status-pill--warning">
          <span class="status-dot dot--warning"></span>
          <span>{{ t('settings.shared.unsaved') }}</span>
        </span>
      </div>
    </header>

    <NAlert v-if="error" type="error" role="alert">{{ error }}</NAlert>
    <NAlert v-if="notice" type="success" role="status">{{ notice }}</NAlert>

    <div v-if="!draft && busy === 'read'" class="editor-loading-state">
      <span>{{ t('settings.github.loading') }}</span>
    </div>
    <div v-else-if="!draft" class="editor-loading-state">
      <span>{{ t('settings.github.notLoaded') }}</span>
      <NButton size="small" :loading="busy === 'read'" @click="load()">{{ t('common.action.reload') }}</NButton>
    </div>

    <NForm v-if="draft" :disabled="Boolean(busy)" label-placement="top" class="editor-form-stack" @submit.prevent="save()">
      <div class="setting-toggle-box">
        <NCheckbox :checked="draft.enabled" @update:checked="v => edit({enabled: v, ...(v ? {clearSecret: false} : {})})">{{ t('settings.github.enableLabel') }}</NCheckbox>
        <p class="setting-toggle-help">{{ t('settings.github.enableHelp') }}</p>
      </div>

      <div class="editor-subpanel">
        <NFormItem :label="t('settings.github.redirectUriLabel')" for="platform-github-oauth-redirect">
          <div class="inline-input-copy">
            <NInput :value="snapshot?.redirect_uri || ''" :input-props="{id:'platform-github-oauth-redirect'}" readonly class="mono-input" />
            <NButton size="small" secondary :disabled="!snapshot?.redirect_uri" @click="copyRedirectUri">{{ t('settings.github.copyRedirectUri') }}</NButton>
          </div>
        </NFormItem>
        <p v-if="copyState === 'copied'" class="copy-feedback copy-feedback--ok">{{ t('settings.github.copySuccess') }}</p>
        <p v-else-if="copyState === 'failed'" class="copy-feedback copy-feedback--err">{{ t('settings.github.copyFailed') }}</p>

        <div class="github-fields-grid">
          <NFormItem label="Client ID" for="platform-github-oauth-id">
            <NInput :value="draft.clientId" :input-props="{id:'platform-github-oauth-id', autocomplete:'off'}" placeholder="Ov23li..." @update:value="editClientId"/>
          </NFormItem>
          <NFormItem label="Client Secret" for="platform-github-oauth-secret">
            <NInput type="password" show-password-on="click" :value="draft.clientSecret" :input-props="{id:'platform-github-oauth-secret', autocomplete:'new-password'}"
              :placeholder="clientIdChanged ? t('settings.github.secretPlaceholderChanged') : snapshot?.has_client_secret ? t('settings.github.secretPlaceholderKeep') : t('settings.shared.unset')" :disabled="draft.clearSecret" @update:value="v => edit({clientSecret: v})"/>
          </NFormItem>
        </div>
        <div v-if="clientIdChanged" class="scope-notice-strip scope-notice-strip--warning">
          <p class="notice-text">{{ t('settings.github.clientIdChangedWarn') }}</p>
        </div>
      </div>

      <div v-if="snapshot?.has_client_secret && !clientIdChanged" class="setting-toggle-box setting-toggle-box--danger">
        <NCheckbox :checked="draft.clearSecret" :disabled="draft.enabled || Boolean(draft.clientSecret)"
          @update:checked="v => edit({clearSecret: v})">{{ t('settings.github.clearSecretLabel') }}</NCheckbox>
      </div>

      <footer class="editor-footer">
        <NButton size="small" secondary :loading="busy === 'read'" @click="load(dirty)">{{ t('settings.shared.reloadLatest') }}</NButton>
        <div class="editor-footer-primary">
          <NButton size="small" :disabled="!dirty || conflict" :loading="busy === 'write'" type="primary" attr-type="submit">{{ t('settings.github.saveButton') }}</NButton>
        </div>
      </footer>
    </NForm>
  </section>
</template>

<style scoped>
.mono-input :deep(input) {
  font-family: var(--id-font-mono);
}
.github-fields-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 12px;
}
.copy-feedback {
  margin: -6px 0 8px 0;
  font-size: 12px;
}
.copy-feedback--ok {
  color: var(--id-status-success);
}
.copy-feedback--err {
  color: var(--id-status-danger);
}
@media (max-width: 760px) {
  .github-fields-grid {
    grid-template-columns: 1fr;
  }
}
</style>

<style scoped src="../components/workspace-settings-shared.css"></style>
