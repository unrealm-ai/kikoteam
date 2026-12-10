<script setup lang="ts">
import { onMounted } from 'vue';
import { NAlert, NButton, NForm, NFormItem, NSwitch } from 'naive-ui';
import { platformSettings, type DeveloperModeSettings } from '../api/platform-settings';
import { useVersionedPlatformSettings } from '../composables/useVersionedPlatformSettings';
import { t } from '../i18n';

const { draft, busy, error, notice, conflict, dirty, edit, load, save, discard } =
  useVersionedPlatformSettings<DeveloperModeSettings, { enabled: boolean }>({
    read: platformSettings.developerMode,
    write: (d, snapshot, signal) => platformSettings.saveDeveloperMode({
      expected_version: snapshot.version, enabled: d.enabled,
    }, signal),
    toDraft: s => ({ enabled: s.enabled }),
    validate: () => undefined,
    errors: {},
  });
onMounted(() => void load());
defineExpose({ dirty, save, discard });
</script>

<template>
  <section class="platform-settings-editor" :aria-label="t('settings.developerMode.title')">
    <header class="editor-card-head">
      <div class="editor-title-block">
        <h2>{{ t('settings.developerMode.title') }}</h2>
        <p class="editor-desc">{{ t('settings.developerMode.desc') }}</p>
      </div>
    </header>
    <NAlert v-if="error" type="error">{{ error }}</NAlert>
    <NAlert v-if="notice" type="success">{{ notice }}</NAlert>
    <NForm v-if="draft" :disabled="Boolean(busy)" @submit.prevent="save()">
      <NFormItem :label="t('settings.developerMode.fieldLabel')">
        <NSwitch :value="draft.enabled" :aria-label="t('settings.developerMode.fieldLabel')" @update:value="enabled => edit({ enabled })" />
      </NFormItem>
      <div class="editor-footer">
        <NButton size="small" secondary :loading="busy === 'read'" @click="load(dirty)">{{ t('settings.shared.reloadLatest') }}</NButton>
        <NButton size="small" :disabled="!dirty || conflict" :loading="busy === 'write'" type="primary" attr-type="submit">{{ t('settings.developerMode.saveButton') }}</NButton>
      </div>
    </NForm>
    <NButton v-else size="small" :loading="busy === 'read'" @click="load()">{{ t('settings.shared.reloadLatest') }}</NButton>
  </section>
</template>

<style scoped src="../components/workspace-settings-shared.css"></style>
