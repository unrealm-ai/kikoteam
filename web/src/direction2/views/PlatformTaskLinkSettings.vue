<script setup lang="ts">
import { onMounted } from 'vue';
import { NAlert, NButton, NCheckbox, NForm, NFormItem, NInput } from 'naive-ui';
import { platformSettings, type TaskLinkSettings } from '../api/platform-settings';
import { useVersionedPlatformSettings } from '../composables/useVersionedPlatformSettings';
import { t } from '../i18n';

type Draft = Pick<TaskLinkSettings, 'origin' | 'enabled'>;

function validate(d: Draft) {
  if (!d.origin.trim()) return undefined;
  try {
    const source = d.origin.trim(), url = new URL(source);
    if (['https:', 'http:'].includes(url.protocol) && url.hostname && !url.username && !url.password &&
        url.pathname === '/' && !/[?#]/.test(source)) return undefined;
  } catch { /* report validation below */ }
  return t('settings.taskLinks.errorInvalidOrigin');
}
const { snapshot, draft, busy, error, notice, conflict, dirty, edit, load, save, discard } =
  useVersionedPlatformSettings<TaskLinkSettings, Draft>({
    read: platformSettings.taskLinks,
    write: (d, snapshot, signal) => platformSettings.saveTaskLinks({
      expected_version: snapshot.version, origin: d.origin.trim(), enabled: d.enabled,
    }, signal),
    toDraft: s => ({ origin: s.origin, enabled: s.enabled }),
    validate,
    errors: () => ({ task_link_settings_version_conflict: t('settings.shared.errorVersionConflictSimple') }),
  });
function editOrigin(origin: string) { edit({ origin }); }
function editEnabled(enabled: boolean) { edit({ enabled }); }
onMounted(() => void load());
defineExpose({ dirty, save, discard });
</script>

<template>
  <section class="platform-settings-editor" :aria-label="t('settings.taskLinks.title')">
    <header class="editor-card-head">
      <div class="editor-title-block">
        <h2>{{ t('settings.taskLinks.title') }}</h2>
        <p class="editor-desc">{{ t('settings.taskLinks.desc') }}</p>
      </div>
      <div v-if="snapshot || dirty" class="editor-meta-pills">
        <span v-if="snapshot" class="mono-pill tabular-num">{{ t('settings.shared.versionLabel', { version: snapshot.version }) }}</span>
        <span v-if="dirty" class="status-pill status-pill--warning">
          <span class="status-dot dot--warning"></span>
          <span>{{ t('settings.shared.unsaved') }}</span>
        </span>
      </div>
    </header>

    <NAlert v-if="error" type="error" role="alert">{{ error }}</NAlert>
    <NAlert v-if="notice" type="success" role="status">{{ notice }}</NAlert>

    <div v-if="!draft && busy === 'read'" class="editor-loading-state">
      <span>{{ t('settings.taskLinks.loading') }}</span>
    </div>
    <div v-else-if="!draft" class="editor-loading-state">
      <span>{{ t('settings.taskLinks.notLoaded') }}</span>
      <NButton size="small" @click="load()">{{ t('common.action.reload') }}</NButton>
    </div>

    <NForm v-if="draft" :disabled="Boolean(busy)" label-placement="top" class="editor-form-stack" @submit.prevent="save()">
      <div class="editor-subpanel">
        <NFormItem :label="t('settings.taskLinks.originLabel')" for="platform-task-origin">
          <NInput :value="draft?.origin || ''" :input-props="{ id: 'platform-task-origin' }" :placeholder="t('settings.taskLinks.originPlaceholder')"
            @update:value="editOrigin" />
        </NFormItem>
        <div class="setting-toggle-box">
          <NCheckbox :checked="draft?.enabled" :disabled="!draft?.origin.trim()" :aria-disabled="!draft?.origin.trim()" aria-describedby="task-link-help"
            @update:checked="editEnabled">{{ t('settings.taskLinks.enableLabel') }}</NCheckbox>
          <p id="task-link-help" class="setting-toggle-help">{{ t('settings.taskLinks.enableHelp') }}</p>
        </div>
      </div>

      <footer class="editor-footer">
        <NButton size="small" secondary :loading="busy === 'read'" @click="load(dirty)">{{ t('settings.shared.reloadLatest') }}</NButton>
        <div class="editor-footer-primary">
          <NButton size="small" :disabled="!dirty || conflict" :loading="busy === 'write'" type="primary" attr-type="submit">{{ t('settings.taskLinks.saveButton') }}</NButton>
        </div>
      </footer>
    </NForm>
  </section>
</template>

<style scoped src="../components/workspace-settings-shared.css"></style>
