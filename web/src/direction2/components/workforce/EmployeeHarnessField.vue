<script setup lang="ts">
import { computed } from 'vue';
import { t } from '../../i18n';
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
      :input-props="{ 'aria-label': t('workforce.employees.engineLabel') }"
      @update:value="v => emit('update:value', v)" />
    <span v-else>{{ harnessLabel(options[0]?.value) }}（{{ protocol === 'codex_local' ? t('workforce.employees.codexLocalOnly') : t('workforce.employees.piProtocolOnly') }}）</span>
    <p>{{ t('workforce.employees.engineLockedHint') }}</p>
  </div>
</template>
