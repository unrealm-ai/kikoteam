<script setup lang="ts">
import { onMounted } from 'vue';
import { NAlert, NButton, NForm, NFormItem, NInput } from 'naive-ui';
import { platformSettings, type WechatDraftSettings } from '../api/platform-settings';
import { useVersionedPlatformSettings } from '../composables/useVersionedPlatformSettings';
import { t } from '../i18n';

const { draft, busy, error, notice, conflict, dirty, edit, load, save, discard } =
  useVersionedPlatformSettings<WechatDraftSettings, { egress_ip: string }>({
    read: platformSettings.wechatDrafts,
    write: (d, snapshot, signal) => platformSettings.saveWechatDrafts({
      expected_version: snapshot.version, egress_ip: d.egress_ip.trim(),
    }, signal),
    toDraft: s => ({ egress_ip: s.egress_ip }),
    validate: d => {
      const value = d.egress_ip.trim();
      if (!value || (/^(?:[0-9]{1,3}\.){3}[0-9]{1,3}$/.test(value) && value.split('.').every(part => Number(part) <= 255))) return undefined;
      return t('settings.wechatDraft.errorInvalidIp');
    },
    errors: () => ({ wechat_settings_version_conflict: t('settings.shared.errorVersionConflictSimple') }),
  });
onMounted(() => void load());
defineExpose({ dirty, save, discard });
</script>

<template>
  <section class="platform-settings-editor" :aria-label="t('settings.wechatDraft.title')">
    <header class="editor-card-head"><div class="editor-title-block">
      <h2>{{ t('settings.wechatDraft.title') }}</h2>
      <p class="editor-desc">{{ t('settings.wechatDraft.desc') }}</p>
    </div></header>
    <NAlert v-if="error" type="error" role="alert">{{ error }}</NAlert>
    <NAlert v-if="notice" type="success" role="status">{{ notice }}</NAlert>
    <NForm v-if="draft" :disabled="Boolean(busy)" label-placement="top" class="editor-form-stack" @submit.prevent="save()">
      <NFormItem :label="t('settings.wechatDraft.fieldLabel')" for="platform-wechat-egress">
        <NInput :value="draft.egress_ip" :input-props="{ id: 'platform-wechat-egress' }" :placeholder="t('settings.wechatDraft.fieldPlaceholder')" @update:value="value => edit({ egress_ip: value })" />
      </NFormItem>
      <footer class="editor-footer">
        <NButton size="small" secondary :loading="busy === 'read'" @click="load(dirty)">{{ t('settings.shared.reloadLatest') }}</NButton>
        <NButton size="small" type="primary" attr-type="submit" :disabled="!dirty || conflict" :loading="busy === 'write'">{{ t('settings.wechatDraft.saveButton') }}</NButton>
      </footer>
    </NForm>
    <NButton v-else size="small" :loading="busy === 'read'" @click="load()">{{ t('settings.wechatDraft.loadButton') }}</NButton>
  </section>
</template>
<style scoped src="../components/workspace-settings-shared.css"></style>
