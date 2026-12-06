<script setup lang="ts">
import { onMounted } from 'vue';
import { NAlert, NButton, NForm, NFormItem, NInput } from 'naive-ui';
import { platformSettings, type WechatDraftSettings } from '../api/platform-settings';
import { useVersionedPlatformSettings } from '../composables/useVersionedPlatformSettings';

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
      return '请填写公网出口 IPv4。';
    },
    errors: { wechat_settings_version_conflict: '设置已被更新，请先读取最新版本。' },
  });
onMounted(() => void load());
defineExpose({ dirty, save, discard });
</script>

<template>
  <section class="platform-settings-editor" aria-label="微信公众号出口 IP">
    <header class="editor-card-head"><div class="editor-title-block">
      <h2>微信公众号出口 IP</h2>
      <p class="editor-desc">填写 KIKO 请求微信 API 时使用的固定公网 IPv4。它会显示在公众号插件的接入说明中，不会改变服务器的网络出口。</p>
    </div></header>
    <NAlert v-if="error" type="error" role="alert">{{ error }}</NAlert>
    <NAlert v-if="notice" type="success" role="status">{{ notice }}</NAlert>
    <NForm v-if="draft" :disabled="Boolean(busy)" label-placement="top" class="editor-form-stack" @submit.prevent="save()">
      <NFormItem label="公众号出口 IP" for="platform-wechat-egress">
        <NInput :value="draft.egress_ip" :input-props="{ id: 'platform-wechat-egress' }" placeholder="留空停用公众号草稿连接" @update:value="value => edit({ egress_ip: value })" />
      </NFormItem>
      <footer class="editor-footer">
        <NButton size="small" secondary :loading="busy === 'read'" @click="load(dirty)">读取最新版本</NButton>
        <NButton size="small" type="primary" attr-type="submit" :disabled="!dirty || conflict" :loading="busy === 'write'">保存公众号出口 IP</NButton>
      </footer>
    </NForm>
    <NButton v-else size="small" :loading="busy === 'read'" @click="load()">读取设置</NButton>
  </section>
</template>
<style scoped src="../components/workspace-settings-shared.css"></style>
