<script setup lang="ts">
const developerConsole = 'https://developers.weixin.qq.com/';
</script>

<template>
  <p class="resource-hint-sm">
    <a :href="developerConsole" target="_blank" rel="noopener noreferrer">微信开发者平台</a>
    → 我的业务与服务 → 公众号。选择账号后，获取 AppID 和 AppSecret，并将下方 IP 加入 IP 白名单。
  </p>
</template>
