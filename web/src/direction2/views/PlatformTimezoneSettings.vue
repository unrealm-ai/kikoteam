<script setup lang="ts">
import { onMounted } from 'vue';
import { NAlert, NButton, NForm, NFormItem, NInput } from 'naive-ui';
import { platformSettings, type TimezoneSettings } from '../api/platform-settings';
import { useVersionedPlatformSettings } from '../composables/useVersionedPlatformSettings';
import { t } from '../i18n';

const { draft, busy, error, notice, conflict, dirty, edit, load, save, discard } =
  useVersionedPlatformSettings<TimezoneSettings, { timezone: string }>({
    read: platformSettings.timezone,
    write: (d, snapshot, signal) => platformSettings.saveTimezone({
      expected_version: snapshot.version, timezone: d.timezone.trim(),
    }, signal),
    toDraft: s => ({ timezone: s.timezone }),
    validate: d => d.timezone.trim() ? undefined : t('settings.timezone.errorRequired'),
    errors: {},
  });
onMounted(() => void load());
defineExpose({ dirty, save, discard });
</script>

<template>
  <section class="platform-settings-editor" :aria-label="t('settings.timezone.ariaLabel')">
    <header class="editor-card-head">
      <div class="editor-title-block">
        <h2>{{ t('settings.timezone.title') }}</h2>
        <p class="editor-desc">{{ t('settings.timezone.desc') }}</p>
      </div>
    </header>
    <NAlert v-if="error" type="error">{{ error }}</NAlert>
    <NAlert v-if="notice" type="success">{{ notice }}</NAlert>
    <NForm v-if="draft" :disabled="Boolean(busy)" @submit.prevent="save()">
      <NFormItem :label="t('settings.timezone.fieldLabel')">
        <NInput :value="draft.timezone" :input-props="{ id: 'platform-schedule-timezone' }"
          placeholder="Asia/Shanghai" maxlength="128" @update:value="v => edit({ timezone: v })" />
      </NFormItem>
      <div class="editor-footer">
        <NButton size="small" secondary :loading="busy === 'read'" @click="load(dirty)">{{ t('settings.shared.reloadLatest') }}</NButton>
        <NButton size="small" :disabled="!dirty || conflict" :loading="busy === 'write'" type="primary" attr-type="submit">{{ t('settings.timezone.saveButton') }}</NButton>
      </div>
    </NForm>
    <NButton v-else size="small" :loading="busy === 'read'" @click="load()">{{ t('settings.timezone.loadButton') }}</NButton>
  </section>
</template>

<style scoped src="../components/workspace-settings-shared.css"></style>
