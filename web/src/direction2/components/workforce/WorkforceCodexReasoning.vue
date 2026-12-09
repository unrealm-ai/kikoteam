<script setup lang="ts">
import { computed } from 'vue';
import { NSelect } from 'naive-ui';
import type { DigitalEmployee } from '../../types';

const props = defineProps<{
  reasoning: NonNullable<DigitalEmployee['codexReasoning']>;
  value?: string | null;
  disabled: boolean;
}>();
const emit = defineEmits<{ 'update:value': [value: string | null] }>();
const options = computed(() => [
  { label: `模型默认（${props.reasoning.configured_default || props.reasoning.default}）`, value: '' },
  ...props.reasoning.options.map(value => ({ label: value, value })),
]);
const selected = computed(() => props.value && props.reasoning.options.includes(props.value) ? props.value : '');
</script>

<template>
  <label>推理强度</label>
  <NSelect :value="selected" :disabled="disabled" :options="options" @update:value="value => emit('update:value', value || null)" />
  <p class="field-note">只影响该员工，从下一轮开始生效。</p>
</template>
