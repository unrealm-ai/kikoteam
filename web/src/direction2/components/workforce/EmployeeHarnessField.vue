<script setup lang="ts">
import { computed } from 'vue';
import { NSelect } from 'naive-ui';
import { employeeHarnessOptions, harnessLabel, type EmployeeHarness } from '../../api/models';
import type { ModelProtocol } from '../../types';

const props = defineProps<{ protocol: ModelProtocol; value: EmployeeHarness }>();
const emit = defineEmits<{ 'update:value': [value: EmployeeHarness] }>();
const options = computed(() => employeeHarnessOptions(props.protocol));
</script>

<template>
  <div style="width: 100%;">
    <NSelect v-if="options.length > 1" :value="value" :options="options"
      :input-props="{ 'aria-label': '执行引擎' }"
      @update:value="v => emit('update:value', v)" />
    <span v-else>{{ harnessLabel(options[0]?.value) }}（{{ protocol === 'codex_local' ? '本地 Codex 固定' : '该协议仅支持 Pi' }}）</span>
    <p>员工创建后不可更换引擎。</p>
  </div>
</template>
