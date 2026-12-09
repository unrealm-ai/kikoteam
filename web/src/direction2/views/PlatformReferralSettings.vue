<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { NAlert, NButton, NCheckbox } from 'naive-ui';
import { referralsApi, referralSettingsChanged } from '../api/referrals';
import { t } from '../i18n';

const settings = ref<Awaited<ReturnType<typeof referralsApi.settings>>>();
const enabled = ref(false), busy = ref(false), error = ref(''), saved = ref(false);

async function load() {
  busy.value = true;
  error.value = '';
  saved.value = false;
  try {
    settings.value = await referralsApi.settings();
    enabled.value = settings.value.enabled;
  } catch (e) {
    error.value = e instanceof Error ? e.message : t('settings.referral.loadFailed');
  } finally {
    busy.value = false;
  }
}
async function save() {
  if (busy.value || !settings.value) return;
  busy.value = true;
  error.value = '';
  saved.value = false;
  try {
    settings.value = await referralsApi.saveSettings({ version: settings.value.version, enabled: enabled.value });
    enabled.value = settings.value.enabled;
    saved.value = true;
    window.dispatchEvent(new window.Event(referralSettingsChanged));
  } catch (e) {
    error.value = e instanceof Error ? e.message : t('settings.shared.saveFailed');
  } finally {
    busy.value = false;
  }
}
onMounted(load);
</script>

<template>
  <form class="registration-setting-card" @submit.prevent="save">
    <div class="signup-bonus-copy">
      <strong>{{ t('settings.referral.title') }}</strong>
      <span class="sub-desc">{{ t('settings.referral.desc') }}</span>
      <NAlert v-if="error" type="error">{{ error }} <NButton text :disabled="busy" @click="load">{{ t('common.action.reload') }}</NButton></NAlert>
      <span v-if="saved" class="sub-desc" role="status">{{ t('settings.referral.savedNotice') }}</span>
    </div>
    <div class="signup-bonus-control">
      <NCheckbox v-model:checked="enabled" :disabled="busy || !settings" @update:checked="saved = false">{{ t('settings.referral.enableLabel') }}</NCheckbox>
      <NButton attr-type="submit" type="primary" size="small" :loading="busy" :disabled="!settings || enabled === settings.enabled">{{ t('settings.referral.saveButton') }}</NButton>
    </div>
  </form>
</template>

<style scoped src="../components/registration-settings-cards.css"></style>
