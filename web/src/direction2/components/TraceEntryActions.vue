<script setup lang="ts">
import { NButton, useMessage } from 'naive-ui';
import { traceLocation, type TraceKind } from '../api/trace-replay';
import { t } from '../i18n';
import { copyText } from '../utils/clipboard';

const props = defineProps<{ workspace: string; kind: TraceKind; id: string; label: string }>();
const message = useMessage();
async function copy() {
  try {
    await copyText(props.id);
    message.success(t('tasks.trace.copiedLabel', { label: props.label }));
  } catch {
    message.error(t('tasks.shared.copyFailed'));
  }
}
</script>

<template>
  <NButton tag="a" size="tiny" secondary :href="traceLocation(workspace, kind, id)">{{ t('tasks.trace.viewTrace') }}</NButton>
  <NButton size="tiny" text @click="copy">{{ t('tasks.trace.copyLabel', { label }) }}</NButton>
</template>
