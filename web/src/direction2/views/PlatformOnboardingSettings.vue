<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { NAlert, NButton, NPopconfirm } from 'naive-ui';
import { D2ApiError } from '../api/client';
import { platformSettings, type MarketOnboardingSettings } from '../api/platform-settings';
import { intlLocale, t } from '../i18n';

const snapshot = ref<MarketOnboardingSettings>();
const busy = ref<'read' | 'write'>();
const error = ref('');
const notice = ref('');
const conflict = ref(false);
const controller = new AbortController();
const { signal } = controller;

const formattedResetAt = computed(() => {
  const raw = snapshot.value?.reset_at;
  if (!raw) return '';
  const date = new Date(raw);
  if (Number.isNaN(date.getTime())) return raw;
  return date.toLocaleString(intlLocale(), { hour12: false });
});

function formatError(e: unknown, fallback: string): string {
  if (!(e instanceof D2ApiError)) return fallback;
  if (e.status === 401 || e.status === 403) {
    return t('settings.shared.errorNoPermission');
  }
  if (e.status === 409) {
    conflict.value = true;
    return t('settings.onboarding.errorConflict');
  }
  return e.message || fallback;
}

async function load() {
  if (busy.value) return;
  busy.value = 'read';
  error.value = '';
  notice.value = '';
  try {
    const latest = await platformSettings.marketOnboarding(signal);
    if (signal.aborted) return;
    snapshot.value = latest;
    conflict.value = false;
  } catch (e) {
    if (!signal.aborted) error.value = formatError(e, t('settings.shared.errorReadFailed'));
  } finally {
    if (!signal.aborted) busy.value = undefined;
  }
}

async function resetAll() {
  const current = snapshot.value;
  if (!current || busy.value || conflict.value) return;
  busy.value = 'write';
  error.value = '';
  notice.value = '';
  try {
    const updated = await platformSettings.resetMarketOnboarding({ expected_version: current.reset_version }, signal);
    if (signal.aborted) return;
    snapshot.value = updated;
    conflict.value = false;
    notice.value = t('settings.onboarding.resetSuccessNotice', { version: updated.reset_version });
  } catch (e) {
    if (!signal.aborted) {
      error.value = formatError(e, t('settings.onboarding.errorResetUnconfirmed'));
    }
  } finally {
    if (!signal.aborted) busy.value = undefined;
  }
}

onMounted(() => void load());
onUnmounted(() => controller.abort());
</script>

<template>
  <section class="platform-settings-editor onboarding-settings-editor" :aria-label="t('settings.onboarding.ariaLabel')">
    <header class="editor-card-head">
      <div class="editor-title-block">
        <h2>{{ t('settings.onboarding.title') }}</h2>
        <p class="editor-desc">
          {{ t('settings.onboarding.desc') }}
        </p>
      </div>
      <div v-if="snapshot" class="editor-meta-pills">
        <span class="mono-pill tabular-num">{{ t('settings.shared.versionVLabel', { version: snapshot.reset_version }) }}</span>
        <span class="status-pill" :class="snapshot.reset_version > 0 ? 'status-pill--info' : 'status-pill--muted'">
          <span class="status-dot" :class="snapshot.reset_version > 0 ? 'dot--info' : 'dot--muted'"></span>
          <span>{{ snapshot.reset_version > 0 ? t('settings.onboarding.statusReset') : t('settings.onboarding.statusInitial') }}</span>
        </span>
      </div>
    </header>

    <NAlert v-if="error" type="error" role="alert">{{ error }}</NAlert>
    <NAlert v-if="notice" type="success" role="status">{{ notice }}</NAlert>

    <div v-if="!snapshot && busy === 'read'" class="editor-loading-state">
      <span>{{ t('settings.onboarding.loading') }}</span>
    </div>
    <div v-else-if="!snapshot" class="editor-loading-state">
      <span>{{ t('settings.onboarding.notLoaded') }}</span>
      <NButton size="small" @click="load()">{{ t('common.action.reload') }}</NButton>
    </div>

    <div v-else class="editor-form-stack">
      <div class="setting-toggle-box">
        <p class="onboarding-reset-status">
          <template v-if="snapshot.reset_version > 0 && formattedResetAt">
            {{ t('settings.onboarding.lastResetAt') }}<span class="tabular-num">{{ formattedResetAt }}</span>
          </template>
          <template v-else>
            {{ t('settings.onboarding.neverReset') }}
          </template>
        </p>
        <p class="setting-toggle-help">
          {{ t('settings.onboarding.resetHelp') }}
        </p>
      </div>

      <footer class="editor-footer">
        <NButton size="small" secondary :loading="busy === 'read'" :disabled="busy === 'write'" @click="load()">{{ t('settings.shared.reloadLatest') }}</NButton>
        <div class="editor-footer-primary">
          <NPopconfirm @positive-click="resetAll">
            <template #trigger>
              <NButton size="small" type="warning" secondary :disabled="Boolean(busy) || conflict" :loading="busy === 'write'">
                {{ t('settings.onboarding.resetButton') }}
              </NButton>
            </template>
            {{ t('settings.onboarding.resetConfirm') }}
          </NPopconfirm>
        </div>
      </footer>
    </div>
  </section>
</template>

<style scoped src="../components/workspace-settings-shared.css"></style>
<style scoped>
.onboarding-settings-editor {
  max-width: 780px;
}
.onboarding-reset-status {
  margin: 0;
  font-size: 13px;
  font-weight: 500;
  color: var(--id-text-primary);
}
</style>
