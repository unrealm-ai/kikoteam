<script setup lang="ts">
import { copyText } from '../utils/clipboard';
import { computed, onUnmounted, ref, watch } from 'vue';
import { NAlert, NButton, NSpace } from 'naive-ui';
import { beginWeComRegistration, type WeComRegistrationCredentials, type WeComRegistrationStatus } from '../api/wecom-registration';
import { t } from '../i18n';

const props = defineProps<{ context: string; disabled?: boolean; employeeName?: string; existingBinding?: boolean }>();
const emit = defineEmits<{ credentials: [WeComRegistrationCredentials]; busyChanged: [boolean] }>();
const copyNotice = ref('');
async function copyName() { try { await copyText(props.employeeName ?? ''); copyNotice.value = t('channels.wecomReg.nameCopied'); } catch { copyNotice.value = t('channels.wecomReg.nameCopyFailed'); } }
const status = ref<WeComRegistrationStatus | null>(null);
const pending = computed(() => status.value === 'waiting' || status.value === 'ready');
let attempt: ReturnType<typeof beginWeComRegistration> | undefined;
let generation = 0;
watch(pending, value => emit('busyChanged', value), { flush: 'sync' });
function cancel() {
  generation++;
  attempt?.cancel();
  attempt = undefined;
  if (pending.value) status.value = 'cancelled';
}
function start() {
  if (props.disabled || pending.value) return;
  const current = ++generation;
  const context = props.context;
  attempt = beginWeComRegistration({
    host: window,
    onStatus(value) { if (current === generation && context === props.context) status.value = value; },
    onCredentials(value) {
      if (current === generation && context === props.context && !props.disabled) emit('credentials', value);
    },
  });
}
watch(() => props.context, () => { cancel(); status.value = null; });
watch(() => props.disabled, value => { if (value && pending.value) cancel(); });
onUnmounted(() => { cancel(); emit('busyChanged', false); });
</script>
<template>
  <section class="wecom-registration" :aria-label="t('channels.wecomReg.ariaLabel')">
    <p class="field-note">{{ existingBinding ? t('channels.wecomReg.introRebind') : t('channels.wecomReg.introNew') }}</p>
    <p v-if="employeeName" class="field-note">{{ t('channels.wecomReg.botNameLabel', { name: employeeName }) }} <NButton size="tiny" quaternary @click="copyName">{{ t('channels.shared.copyName') }}</NButton>{{ t('channels.wecomReg.botNameSuffix') }}<span role="status">{{copyNotice}}</span></p>
    <NSpace>
      <NButton type="primary" secondary :disabled="disabled || pending" @click="start">{{ t('channels.wecomReg.startScan') }}</NButton>
      <NButton v-if="pending" @click="cancel">{{ t('channels.wecomReg.cancelScan') }}</NButton>
    </NSpace>
    <NAlert v-if="pending" type="info" role="status">{{ t('channels.wecomReg.pendingNotice') }}</NAlert>
    <NAlert v-else-if="status === 'received'" type="success" role="status">{{ existingBinding ? t('channels.wecomReg.receivedRebind') : t('channels.wecomReg.receivedNew') }}</NAlert>
    <NAlert v-else-if="status === 'blocked'" type="warning" role="alert">{{ t('channels.wecomReg.blocked') }}</NAlert>
    <NAlert v-else-if="status === 'expired'" type="warning" role="alert">{{ t('channels.wecomReg.expired') }}</NAlert>
    <NAlert v-else-if="status === 'failed'" type="warning" role="alert">{{ t('channels.wecomReg.failed') }}</NAlert>
    <NAlert v-else-if="status === 'cancelled'" type="info" role="status">{{ t('channels.wecomReg.cancelled') }}</NAlert>
  </section>
</template>
<style scoped>.wecom-registration{display:grid;gap:12px;min-width:0}.wecom-registration p{margin:0}</style>
