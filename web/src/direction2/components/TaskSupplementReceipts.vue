<script setup lang="ts">
import type { TaskReport, TaskSupplementReceipt } from '../api/tasks';
import { t } from '../i18n';
defineProps<{ report: TaskReport | null }>();
function receiptText(state: TaskSupplementReceipt['context_state']) {
  if (state === 'committed') return t('tasks.supplements.state.committed');
  if (state === 'absent') return t('tasks.supplements.state.absent');
  if (state === 'pending') return t('tasks.supplements.state.pending');
  return t('tasks.supplements.state.unknown');
}
</script>
<template>
  <details v-if="report?.supplement_receipts?.length" class="task-supplements">
    <summary>{{ t('tasks.supplements.summary', { count: `${report.supplement_receipts.length}${report.supplement_receipts_truncated ? '+' : ''}` }) }}</summary>
    <ul>
      <li v-for="receipt in report.supplement_receipts" :key="receipt.input_id">{{ t('tasks.supplements.item', { seq: receipt.input_seq, state: receiptText(receipt.context_state) }) }}</li>
    </ul>
    <p>{{ t('tasks.supplements.note') }}</p>
  </details>
</template>
<style scoped>
.task-supplements{padding:0 18px;font-size:12px;color:var(--id-text-secondary)}
summary{cursor:pointer;padding-block:6px}
ul{padding-inline-start:20px}
p{color:var(--id-text-muted)}
</style>
