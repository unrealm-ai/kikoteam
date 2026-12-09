<script setup lang="ts">
import type { PluginAccount } from '../api/capabilities';
import { t } from '../i18n';
defineProps<{ account: PluginAccount | undefined }>();
</script>

<template>
  <section :aria-label="t('resources.tools.heading')">
    <template v-if="account?.enabled && account.validated">
      <strong>{{ t('resources.tools.headingWithCount', { count: account.tools.length }) }}</strong>
      <p v-if="!account.tools.length">{{ t('resources.tools.empty') }}</p>
      <ul v-else>
        <li v-for="tool in account.tools" :key="tool.name">
          <code>{{ tool.name }}</code>
          <p v-if="tool.description" class="resource-hint-sm">{{ tool.description }}</p>
        </li>
      </ul>
    </template>
    <p v-else class="resource-hint-sm">{{ t('resources.tools.lazyHint') }}</p>
  </section>
</template>
