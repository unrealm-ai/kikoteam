<script setup lang="ts">
import { onMounted } from 'vue';
import { NAlert, NButton, NCheckbox, NForm } from 'naive-ui';
import { platformSettings, type ChannelDownloadSettings } from '../api/platform-settings';
import { useVersionedPlatformSettings } from '../composables/useVersionedPlatformSettings';
import { t } from '../i18n';

type Draft = Pick<ChannelDownloadSettings, 'validate_public_ip'>;
const {snapshot, draft, busy, error, notice, conflict, dirty, edit, load, save, discard} =
  useVersionedPlatformSettings<ChannelDownloadSettings, Draft>({
    read: platformSettings.channelDownloads,
    write: (d, snapshot, signal) => platformSettings.saveChannelDownloads({
      expected_version: snapshot.version,
      validate_public_ip: d.validate_public_ip,
    }, signal),
    toDraft: s => ({validate_public_ip: s.validate_public_ip}),
    validate: () => undefined,
    errors: {},
  });

onMounted(() => void load());
defineExpose({ dirty, save, discard });
</script>

<template>
  <section class="platform-settings-editor" :aria-label="t('settings.channelDownloads.ariaLabel')">
    <header class="editor-card-head">
      <div class="editor-title-block">
        <h2>{{ t('settings.channelDownloads.title') }}</h2>
        <p class="editor-desc">{{ t('settings.channelDownloads.desc') }}</p>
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
      <span>{{ t('settings.channelDownloads.loading') }}</span>
    </div>
    <div v-else-if="!draft" class="editor-loading-state">
      <span>{{ t('settings.channelDownloads.notLoaded') }}</span>
      <NButton size="small" @click="load()">{{ t('common.action.reload') }}</NButton>
    </div>

    <NForm v-if="draft" :disabled="Boolean(busy)" class="editor-form-stack" @submit.prevent="save()">
      <div class="setting-toggle-box">
        <NCheckbox :checked="draft.validate_public_ip" aria-describedby="channel-download-public-ip-help"
          @update:checked="v => edit({validate_public_ip: v})">{{ t('settings.channelDownloads.validatePublicIp') }}</NCheckbox>
        <p id="channel-download-public-ip-help" class="setting-toggle-help">
          {{ t('settings.channelDownloads.validatePublicIpHelp') }}
        </p>
      </div>

      <footer class="editor-footer">
        <NButton size="small" secondary :loading="busy === 'read'" @click="load(dirty)">{{ t('settings.shared.reloadLatest') }}</NButton>
        <div class="editor-footer-primary">
          <NButton size="small" :disabled="!dirty || conflict" :loading="busy === 'write'" type="primary" attr-type="submit">{{ t('settings.channelDownloads.saveButton') }}</NButton>
        </div>
      </footer>
    </NForm>
  </section>
</template>

<style scoped src="../components/workspace-settings-shared.css"></style>
