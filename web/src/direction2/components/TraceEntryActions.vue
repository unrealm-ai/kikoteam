<script setup lang="ts">
import { NButton, useMessage } from 'naive-ui';
import { traceLocation, type TraceKind } from '../api/trace-replay';
import { copyText } from '../utils/clipboard';

const props = defineProps<{ workspace: string; kind: TraceKind; id: string; label: string }>();
const message = useMessage();
async function copy() {
  try {
    await copyText(props.id);
    message.success('已复制' + props.label);
  } catch {
    message.error('复制失败');
  }
}
</script>

<template>
  <NButton tag="a" size="tiny" secondary :href="traceLocation(workspace, kind, id)">查看 Trace</NButton>
  <NButton size="tiny" text @click="copy">复制{{ label }}</NButton>
</template>
