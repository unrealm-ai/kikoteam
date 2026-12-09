<script setup lang="ts">
import { computed } from 'vue';
import { NSelect } from 'naive-ui';
import { codexEffortOptions } from '../../api/models';
import { t } from '../../i18n';
import type { DigitalEmployee } from '../../types';

const props = defineProps<{
  reasoning: NonNullable<DigitalEmployee['codexReasoning']>;
  value?: string | null;
  disabled: boolean;
}>();
const emit = defineEmits<{ 'update:value': [value: string | null] }>();
const options = computed(() => codexEffortOptions(props.reasoning));
const selected = computed(() => props.value && props.reasoning.options.includes(props.value) ? props.value : '');
</script>

<template>
  <label>{{ t('workforce.view.thinkingLevelLabel') }}</label>
  <NSelect :value="selected" :disabled="disabled" :options="options" @update:value="value => emit('update:value', value || null)" />
  <p class="field-note">{{ t('workforce.view.reasoningEffectHint') }}</p>
</template>
