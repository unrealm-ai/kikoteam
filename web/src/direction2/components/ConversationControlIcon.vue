<script setup lang="ts">
defineProps<{ kind: 'send' | 'stop' }>();
</script>

<template>
  <svg v-if="kind === 'stop'" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
    <rect x="5.25" y="5.25" width="9.5" height="9.5" rx="2" />
  </svg>
  <svg v-else viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="2.15" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M10 15.25v-10.5M5.75 9l4.25-4.25L14.25 9" />
  </svg>
</template>
