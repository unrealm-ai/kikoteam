<script setup lang="ts">
import { computed } from 'vue';
import { useI18n, type LocaleCode } from '../i18n';

const props = withDefaults(
  defineProps<{
    variant?: 'pill' | 'ghost' | 'menu';
    compact?: boolean;
  }>(),
  {
    variant: 'pill',
    compact: false,
  },
);

const { locale, availableLocales, setLocale, t } = useI18n();

const isBinary = computed(() => availableLocales.value.length <= 2);

const nextOption = computed(() => {
  const list = availableLocales.value;
  const idx = list.findIndex((item) => item.code === locale.value);
  return list[(idx + 1) % list.length] ?? list[0];
});

function select(code: LocaleCode) {
  setLocale(code, { persist: true, syncUrl: true });
}

function handleSelectChange(event: Event) {
  const target = event.target as HTMLSelectElement | null;
  if (target?.value) {
    select(target.value);
  }
}
</script>

<template>
  <div
    class="kiko-lang-switcher"
    :class="[`kiko-lang-switcher--${props.variant}`, { 'kiko-lang-switcher--compact': props.compact }]"
    data-testid="language-switcher"
  >
    <button
      v-if="isBinary && props.variant === 'ghost' && nextOption"
      type="button"
      class="kiko-lang-btn kiko-lang-btn--single"
      :aria-label="t('common.lang.switchTo', { label: nextOption.label })"
      :title="t('common.lang.switchTo', { label: nextOption.label })"
      @click="select(nextOption.code)"
    >
      <span class="kiko-lang-globe" aria-hidden="true">🌐</span>
      <span>{{ props.compact ? nextOption.shortLabel : nextOption.label }}</span>
    </button>

    <div
      v-else-if="isBinary"
      class="kiko-lang-segmented"
      role="group"
      :aria-label="t('common.lang.label')"
    >
      <button
        v-for="opt in availableLocales"
        :key="opt.code"
        type="button"
        class="kiko-lang-seg-btn"
        :class="{ 'is-active': locale === opt.code }"
        :aria-pressed="locale === opt.code"
        :aria-label="t('common.lang.switchTo', { label: opt.label })"
        :data-locale="opt.code"
        @click="select(opt.code)"
      >
        {{ props.compact || props.variant === 'pill' ? opt.shortLabel : opt.label }}
      </button>
    </div>

    <label v-else class="kiko-lang-select-wrap">
      <span class="kiko-lang-sr">{{ t('common.lang.label') }}</span>
      <select
        class="kiko-lang-select"
        :value="locale"
        :aria-label="t('common.lang.label')"
        @change="handleSelectChange"
      >
        <option v-for="opt in availableLocales" :key="opt.code" :value="opt.code">
          {{ opt.label }}
        </option>
      </select>
    </label>
  </div>
</template>

<style scoped>
.kiko-lang-switcher {
  display: inline-flex;
  align-items: center;
  flex-shrink: 0;
}

.kiko-lang-segmented {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border-radius: 999px;
  border: 1px solid var(--d2-border, #e6e4dd);
  background: var(--d2-bg-subtle, #f4f3ef);
}

.kiko-lang-switcher--menu .kiko-lang-segmented {
  width: 100%;
  border-radius: 6px;
}

.kiko-lang-seg-btn {
  appearance: none;
  border: 0;
  background: transparent;
  color: var(--d2-text-secondary, #57534e);
  font-size: 12px;
  font-weight: 500;
  line-height: 1;
  padding: 5px 9px;
  border-radius: 999px;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
  white-space: nowrap;
}

.kiko-lang-switcher--menu .kiko-lang-seg-btn {
  flex: 1;
  border-radius: 4px;
  padding: 6px 8px;
}

.kiko-lang-switcher--compact .kiko-lang-seg-btn {
  font-size: 11px;
  padding: 4px 7px;
}

.kiko-lang-seg-btn:hover {
  color: var(--d2-text-primary, #1c1917);
}

.kiko-lang-seg-btn.is-active {
  background: var(--d2-surface, #ffffff);
  color: var(--d2-text-primary, #1c1917);
  box-shadow: 0 1px 2px rgba(16, 19, 18, 0.08);
  font-weight: 600;
}

.kiko-lang-btn--single {
  appearance: none;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: 1px solid var(--d2-border, #e6e4dd);
  background: transparent;
  color: var(--d2-text-secondary, #57534e);
  font-size: 12px;
  font-weight: 500;
  padding: 4px 10px;
  border-radius: 999px;
  cursor: pointer;
  transition: border-color 0.15s ease, color 0.15s ease, background-color 0.15s ease;
}

.kiko-lang-btn--single:hover {
  color: var(--d2-text-primary, #1c1917);
  background: var(--d2-bg-subtle, #f4f3ef);
}

.kiko-lang-globe {
  font-size: 12px;
  line-height: 1;
}

.kiko-lang-select {
  border: 1px solid var(--d2-border, #e6e4dd);
  background: var(--d2-surface, #ffffff);
  color: var(--d2-text-primary, #1c1917);
  font-size: 12px;
  border-radius: 6px;
  padding: 4px 8px;
  cursor: pointer;
}

.kiko-lang-sr {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0, 0, 0, 0);
  white-space: nowrap;
}
</style>
