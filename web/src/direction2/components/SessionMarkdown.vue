<script setup lang="ts">
import { computed } from 'vue';
import { renderSessionMarkdown } from '../utils/session-markdown';
const props = defineProps<{ text: string }>();
const html = computed(() => renderSessionMarkdown(props.text));
</script>
<template><div class="session-markdown" v-html="html" /></template>
<style scoped>
.session-markdown {
  min-width: 0;
  overflow-wrap: anywhere;
  font-size: var(--gb-prose-size, 15px);
  line-height: var(--gb-prose-line, 22px);
  color: var(--gb-text-primary, var(--id-text-primary));
}
.session-markdown :deep(> :first-child) { margin-top: 0; }
.session-markdown :deep(> :last-child) { margin-bottom: 0; }
.session-markdown :deep(p) { margin: 8px 0; }
.session-markdown :deep(h1),
.session-markdown :deep(h2),
.session-markdown :deep(h3),
.session-markdown :deep(h4) {
  margin: 16px 0 8px;
  line-height: 1.38;
  font-weight: 600;
  letter-spacing: -0.012em;
  color: var(--gb-text-primary, var(--id-text-primary));
}
.session-markdown :deep(h1) { font-size: 18px; }
.session-markdown :deep(h2) { font-size: 16px; }
.session-markdown :deep(h3) { font-size: 15px; }
.session-markdown :deep(h4) { font-size: 14px; }
.session-markdown :deep(ul),
.session-markdown :deep(ol) {
  padding-left: 20px;
  margin: 8px 0;
}
.session-markdown :deep(li) { margin: 4px 0; }
.session-markdown :deep(li > p) { margin: 4px 0; }
.session-markdown :deep(blockquote) {
  margin: 10px 0;
  padding: 9px 14px;
  border: 0;
  border-left: 2.5px solid var(--gb-border-primary, rgba(28, 28, 28, 0.22));
  background: var(--gb-bg-elevated, #FFFFFF);
  box-shadow: inset 0 0 0 0.5px var(--gb-border-quaternary, rgba(28, 28, 28, 0.06));
  color: var(--gb-text-secondary, var(--id-text-secondary));
  border-radius: 0 12px 12px 0;
}
.session-markdown :deep(blockquote p) { margin: 0; }
.session-markdown :deep(code) {
  font-family: var(--gb-font-mono, var(--id-font-mono));
  font-size: 12.5px;
  padding: 1.5px 5.5px;
  border-radius: 5px;
  background: rgba(28, 28, 28, 0.07);
  color: var(--gb-text-primary, var(--id-text-primary));
}
.session-markdown :deep(pre) {
  max-width: 100%;
  overflow-x: auto;
  padding: 12px 14px;
  margin: 10px 0;
  border: 0;
  background: var(--gb-bg-elevated, #FFFFFF);
  box-shadow: inset 0 0 0 0.5px var(--gb-border-secondary, rgba(28, 28, 28, 0.10)), 0 1px 3px rgba(28, 28, 28, 0.04);
  border-radius: 12px;
  line-height: 1.62;
  white-space: pre;
}
.session-markdown :deep(pre code) {
  padding: 0;
  background: transparent;
  font-size: 12.5px;
  overflow-wrap: normal;
}
.session-markdown :deep(table) {
  display: block;
  max-width: 100%;
  width: max-content;
  overflow-x: auto;
  border-collapse: collapse;
  margin: 12px 0;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
  background: var(--gb-bg-elevated, #FFFFFF);
  border: 0;
  box-shadow: inset 0 0 0 0.5px var(--gb-border-secondary, rgba(28, 28, 28, 0.12));
  border-radius: 12px;
}
.session-markdown :deep(th),
.session-markdown :deep(td) {
  padding: 8px 12px;
  border-bottom: 1px solid var(--gb-border-quaternary, rgba(28, 28, 28, 0.06));
  min-width: 64px;
}
.session-markdown :deep(td code) {
  white-space: nowrap;
  overflow-wrap: normal;
}
.session-markdown :deep(th) {
  font-weight: 600;
  background: rgba(28, 28, 28, 0.03);
  color: var(--gb-text-secondary, var(--id-text-secondary));
}
.session-markdown :deep(tr:last-child td) { border-bottom: 0; }
.session-markdown :deep(a) {
  color: var(--gb-accent-text, #0B6DD3);
  text-decoration: underline;
  text-decoration-color: rgba(11, 109, 211, 0.35);
  text-underline-offset: 3px;
}
.session-markdown :deep(a:hover) {
  text-decoration-color: var(--gb-accent-text, #0B6DD3);
}
.session-markdown :deep(hr) {
  border: 0;
  border-top: 1px solid var(--gb-border-tertiary, rgba(28, 28, 28, 0.08));
  margin: 14px 0;
}
.session-markdown :deep(.markdown-image-label) {
  color: var(--gb-text-tertiary, var(--id-text-muted));
}
</style>
