<script setup lang="ts">
import { t } from '../i18n';

const developerConsole = 'https://developers.weixin.qq.com/';
</script>

<template>
  <p class="resource-hint-sm">
    <a :href="developerConsole" target="_blank" rel="noopener noreferrer">{{ t('channels.wechatHelp.consoleLink') }}</a>
    {{ t('channels.wechatHelp.steps') }}
  </p>
</template>
