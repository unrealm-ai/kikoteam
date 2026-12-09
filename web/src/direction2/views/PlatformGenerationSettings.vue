<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { NButton, NCheckbox, NSwitch } from 'naive-ui';
import { platformRequest, post } from '../api/platform';
import { D2ApiError } from '../api/client';
import GenerationRecords from './GenerationRecords.vue';
import { t } from '../i18n';

const props = defineProps<{ kind: 'image' | 'video' }>();
const video = props.kind === 'video';
const base = '/platform/default-plugins/' + props.kind + '-generation';
const priceField = video ? 'credits_per_second' : 'credits_per_image';
const limitField = video ? 'workspace_daily_seconds' : 'workspace_daily_image_limit';
interface Config {
  version: number;
  enabled: boolean;
  credential_configured: boolean;
  base_url: string;
  upstream_model_id: string;
  max_concurrent_generations: number;
  credits_per_image?: string;
  credits_per_second?: string;
  workspace_daily_image_limit?: number;
  workspace_daily_seconds?: number;
  timeout_seconds?: number;
  provider?: string;
  edit_enabled?: boolean;
  edit_validated_at?: string;
  release_version?: number;
}
interface TestResult {
  receipt: string;
  expires_at: string;
  preview_mp4?: string;
  preview_png?: string;
}
const live = ref<Config>(),
  draft = ref<Config>(),
  key = ref('');
const form = ref<HTMLFormElement>(),
  action = ref<'' | 'loading' | 'testing' | 'testing-edit' | 'saving'>('');
const error = ref(''),
  notice = ref(''),
  preview = ref(''),
  receipt = ref(''),
  expires = ref(0),
  playable = ref(false);
const editReceipt = ref(''),
  editPreview = ref(''),
  editLoaded = ref(false),
  editExpires = ref(0);
let editExpiryTimer: ReturnType<typeof setTimeout> | undefined;
const editTested = computed(() => !!editReceipt.value && editLoaded.value);
const lifetime = new AbortController();
let expiryTimer: ReturnType<typeof setTimeout> | undefined;
let revision = 0;
const dirty = computed(() => !!key.value || JSON.stringify(draft.value) !== JSON.stringify(live.value));
const needsTest = computed(
  () =>
    !!draft.value &&
    (!live.value?.credential_configured ||
      !!key.value ||
      draft.value.base_url !== live.value.base_url ||
      draft.value.upstream_model_id !== live.value.upstream_model_id ||
      draft.value.provider !== live.value.provider),
);
const needsEditTest = computed(
  () => !!draft.value?.edit_enabled && (needsTest.value || !live.value?.edit_validated_at),
);
const tested = computed(() => !!receipt.value && playable.value);
const pendingTest = computed(() => needsTest.value && !tested.value);
const pendingEditTest = computed(() => !video && needsEditTest.value && !editTested.value);
const saveBlocked = computed(() => dirty.value && (pendingTest.value || pendingEditTest.value));
const savedStatus = computed(() =>
  !live.value?.credential_configured ? t('settings.generation.statusUnconfigured') : live.value.enabled ? t('common.state.enabled') : t('common.state.disabled'),
);
const statusText = computed(() => {
  if (!dirty.value) return notice.value || savedStatus.value;
  if (pendingTest.value && pendingEditTest.value)
    return t('settings.generation.statusNeedBothTests');
  if (pendingTest.value) return t('settings.generation.statusNeedTest');
  if (pendingEditTest.value)
    return needsTest.value
      ? t('settings.generation.statusNeedEditTestChanged')
      : t('settings.generation.statusNeedEditTestEnable');
  return t('settings.generation.statusUnsavedChanges');
});
const modelOptions = computed(() => [
  ...new Set([live.value?.upstream_model_id, video ? 'MiniMax-H3' : ''].filter((v): v is string => !!v)),
]);
const testLabel = computed(() =>
  action.value === 'testing'
    ? t('settings.generation.testing')
    : preview.value
      ? t('settings.generation.retest')
      : video
        ? t('settings.generation.testVideo')
        : t('settings.generation.testImage'),
);
function invalidate() {
  revision++;
  clearTimeout(editExpiryTimer);
  editReceipt.value = editPreview.value = '';
  editLoaded.value = false;
  editExpires.value = 0;
  clearTimeout(expiryTimer);
  preview.value = receipt.value = notice.value = '';
  playable.value = false;
  expires.value = 0;
}
watch(dirty, (changed) => {
  if (changed) notice.value = '';
});
watch(
  () => [key.value, draft.value?.base_url, draft.value?.upstream_model_id, draft.value?.provider],
  invalidate,
  { flush: 'sync' },
);
function discard() {
  invalidate();
  draft.value = live.value && { ...live.value };
  key.value = error.value = notice.value = '';
}
function adopt(config: Config) {
  const price = config[priceField];
  live.value = {
    ...config,
    ...(price ? { [priceField]: price.replace(/(\.\d*?[1-9])0+$|\.0+$/, '$1') } : {}),
  };
  discard();
}
async function load() {
  if (action.value) return;
  action.value = 'loading';
  error.value = '';
  try {
    const result = await platformRequest<Config>(base, { signal: signal(20000) });
    if (!lifetime.signal.aborted) adopt(result);
  } catch (e) {
    if (!lifetime.signal.aborted) error.value = String(e);
  } finally {
    action.value = '';
  }
}
function signal(timeout: number) {
  return AbortSignal.any([lifetime.signal, AbortSignal.timeout(timeout)]);
}
function changes() {
  const d = draft.value,
    old = live.value;
  if (!d || !old) throw new Error(t('settings.generation.errorLoadFirst'));
  const fields: (keyof Config)[] = [
    'enabled',
    'base_url',
    'upstream_model_id',
    priceField,
    limitField,
    'max_concurrent_generations',
  ];
  if (!video) fields.push('provider', 'timeout_seconds', 'edit_enabled');
  return {
    version: old.version,
    ...Object.fromEntries(fields.filter((k) => d[k] !== old[k]).map((k) => [k, d[k]])),
    ...(key.value ? { api_key: key.value } : {}),
  };
}
async function test(edit = false) {
  if (action.value || !form.value?.reportValidity()) return;
  if (edit) {
    clearTimeout(editExpiryTimer);
    editReceipt.value = editPreview.value = '';
    editLoaded.value = false;
    editExpires.value = 0;
  } else {
    clearTimeout(expiryTimer);
    receipt.value = preview.value = '';
    playable.value = false;
    expires.value = 0;
  }
  error.value = '';
  action.value = edit ? 'testing-edit' : 'testing';
  const candidate = revision;
  try {
    const result = await platformRequest<TestResult>(base + '/test', {
      ...post({ ...changes(), ...(edit ? { operation: 'edit' } : {}) }),
      signal: signal(315000),
    });
    if (candidate !== revision || lifetime.signal.aborted) return;
    const bytes = video ? result.preview_mp4 : result.preview_png;
    const end = Date.parse(result.expires_at);
    if (!bytes || !result.receipt || !Number.isFinite(end) || end <= Date.now())
      throw new Error(t('settings.generation.errorInvalidTestResult'));
    if (edit) {
      editReceipt.value = result.receipt;
      editExpires.value = end;
      editPreview.value = 'data:image/png;base64,' + bytes;
      editExpiryTimer = setTimeout(() => {
        editReceipt.value = '';
        editExpires.value = 0;
      }, end - Date.now());
      return;
    }
    preview.value = 'data:' + (video ? 'video/mp4' : 'image/png') + ';base64,' + bytes;
    receipt.value = result.receipt;
    expires.value = end;
    expiryTimer = setTimeout(() => {
      receipt.value = '';
      expires.value = 0;
    }, end - Date.now());
  } catch (e) {
    if (candidate === revision && !lifetime.signal.aborted)
      error.value = e instanceof Error ? e.message : t('settings.generation.errorTestFailed');
  } finally {
    action.value = '';
  }
}
function editPreviewError() {
  editReceipt.value = '';
  editExpires.value = 0;
  editLoaded.value = false;
  error.value = t('settings.generation.errorEditPreviewFailed');
}
function previewError() {
  receipt.value = '';
  expires.value = 0;
  playable.value = false;
  error.value = video
    ? t('settings.generation.errorVideoPreviewFailed')
    : t('settings.generation.errorImagePreviewFailed');
}
async function save() {
  if (action.value || !form.value?.reportValidity()) return false;
  if (!dirty.value) return true;
  if (needsTest.value && (!tested.value || expires.value <= Date.now())) {
    if (expires.value <= Date.now()) {
      receipt.value = '';
      expires.value = 0;
    }
    error.value = t('settings.generation.errorTestBeforeSave');
    return false;
  }
  if (needsEditTest.value && (!editTested.value || editExpires.value <= Date.now())) {
    if (editExpires.value <= Date.now()) {
      editReceipt.value = '';
      editExpires.value = 0;
    }
    error.value = t('settings.generation.errorEditTestBeforeSave');
    return false;
  }
  error.value = notice.value = '';
  action.value = 'saving';
  try {
    const cfg = await platformRequest<Config>(base, {
      method: 'PATCH',
      body: JSON.stringify({
        ...changes(),
        ...(receipt.value ? { receipt: receipt.value } : {}),
        ...(editReceipt.value ? { edit_receipt: editReceipt.value } : {}),
      }),
      signal: signal(20000),
    });
    if (lifetime.signal.aborted) return false;
    adopt(cfg);
    notice.value = t('settings.generation.savedNotice');
    return true;
  } catch (e) {
    if (e instanceof D2ApiError) {
      if (['image_test_required', 'video_test_required', 'version_conflict'].includes(e.code)) {
        receipt.value = '';
        expires.value = 0;
      }
      if (['image_edit_test_required', 'version_conflict'].includes(e.code)) {
        editReceipt.value = '';
        editExpires.value = 0;
      }
    }
    if (!lifetime.signal.aborted) error.value = e instanceof Error ? e.message : t('settings.shared.saveFailed');
    return false;
  } finally {
    action.value = '';
  }
}
onMounted(load);
onUnmounted(() => {
  lifetime.abort();
  clearTimeout(editExpiryTimer);
  clearTimeout(expiryTimer);
});
defineExpose({ dirty, save, discard });
</script>

<template>
  <section :class="['generation-settings', kind + '-settings']">
    <header class="heading">
      <h2>
        <svg
          aria-hidden="true"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.7"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <template v-if="video">
            <rect x="2" y="5" width="14" height="14" rx="3" />
            <path d="m16 10 6-4v12l-6-4z" />
          </template>
          <template v-else>
            <rect x="3" y="3" width="18" height="18" rx="3" />
            <circle cx="9" cy="9" r="1.4" />
            <path d="m4 18 5-5 3 3 3-4 5 6" />
          </template></svg
        >{{ video ? t('settings.generation.titleVideo') : t('settings.generation.titleImage') }}
      </h2>
      <span v-if="live" class="status" :class="{ pending: dirty, enabled: !dirty && live.enabled }">{{
        dirty ? t('settings.generation.statusPendingSave') : savedStatus
      }}</span>
    </header>
    <div v-if="error" class="error" role="alert">
      {{ error }}
      <button type="button" :disabled="!!action" @click="load">
        {{ dirty ? t('settings.generation.discardAndReload') : t('settings.generation.reloadConfig') }}
      </button>
    </div>
    <p v-if="action === 'loading'" role="status">{{ t('settings.generation.loading') }}</p>
    <form v-if="draft" ref="form" @submit.prevent="save">
      <div class="layout">
        <fieldset class="panel connection" :disabled="!!action" :aria-label="t('settings.generation.fieldsetAria')">
          <h3>{{ t('settings.generation.sectionConnection') }}</h3>
          <label
            >{{ video ? t('settings.generation.fieldBaseUrlVideo') : t('settings.generation.fieldBaseUrlImage')
            }}<input v-model.trim="draft.base_url" type="url" required :id="kind + '-service-url'"
          /></label>
          <label
            >{{ t('settings.generation.fieldApiKey') }}<input
              v-model="key"
              :id="kind + '-api-key'"
              type="password"
              autocomplete="new-password"
              :required="!live?.credential_configured || draft.base_url !== live.base_url"
              :placeholder="
                live?.credential_configured && draft.base_url === live.base_url
                  ? t('settings.generation.apiKeyKeepPlaceholder')
                  : t('settings.generation.apiKeyPlaceholder')
              "
          /></label>
          <label
            >{{ t('settings.generation.fieldModelId') }}<input
              v-model="draft.upstream_model_id"
              :id="kind + '-model-id'"
              :list="kind + '-model-options'"
              maxlength="200"
              required
              spellcheck="false"
              autocomplete="off"
              :placeholder="t('settings.generation.modelIdPlaceholder')"
          /></label>
          <datalist :id="kind + '-model-options'">
            <option v-for="model in modelOptions" :key="model" :value="model" />
          </datalist>
          <p class="hint">
            {{ video ? t('settings.generation.modelHintVideo') : t('settings.generation.modelHintImage') }}
          </p>
          <div v-if="!video" class="protocol">
            <NCheckbox
              :checked="draft.provider === 'openai_images_b64_json'"
              :disabled="!!action"
              @update:checked="(v) => (draft!.provider = v ? 'openai_images_b64_json' : 'openai_images')"
              >{{ t('settings.generation.requireBase64') }}</NCheckbox
            >
          </div>
          <div v-if="!video" class="protocol">
            <NCheckbox
              :checked="!!draft.edit_enabled"
              :disabled="!!action"
              @update:checked="(v) => (draft!.edit_enabled = v)"
              >{{ t('settings.generation.enableEdit') }}</NCheckbox
            >
            <p v-if="pendingEditTest" class="hint">
              {{ t('settings.generation.editTestRequiredHint') }}
            </p>
          </div>
          <div class="limits">
            <h3>{{ t('settings.generation.sectionLimits') }}</h3>
            <div class="numbers">
              <label
                >{{ video ? t('settings.generation.priceLabelVideo') : t('settings.generation.priceLabelImage')
                }}<span class="with-unit"
                  ><input
                    v-model="draft[priceField]"
                    :id="kind + '-unit-price'"
                    inputmode="decimal"
                    required
                  /><span>{{ video ? t('settings.generation.priceUnitVideo') : t('settings.generation.priceUnitImage') }}</span></span
                ></label
              >
              <label
                >{{ t('settings.generation.dailyLimitLabel') }}<span class="with-unit"
                  ><input
                    v-model.number="draft[limitField]"
                    type="number"
                    min="1"
                    max="1000000"
                    required
                  /><span>{{ video ? t('settings.generation.unitSeconds') : t('settings.generation.unitImages') }}</span></span
                ></label
              >
              <label
                >{{ t('settings.generation.concurrencyLabel') }}<span class="with-unit"
                  ><input
                    v-model.number="draft.max_concurrent_generations"
                    type="number"
                    min="1"
                    max="1000"
                    required
                  /><span>{{ t('settings.generation.unitTasks') }}</span></span
                ></label
              >
            </div>
            <p class="hint">{{ t('settings.generation.dailyLimitResetHint') }}</p>
            <label v-if="!video" class="timeout"
              >{{ t('settings.generation.timeoutLabel') }}<span class="with-unit"
                ><input
                  v-model.number="draft.timeout_seconds"
                  type="number"
                  min="1"
                  max="300"
                  required
                /><span>{{ t('settings.generation.unitSeconds') }}</span></span
              ></label
            >
          </div>
          <div class="enable">
            <label :id="kind + '-enable-label'">{{ t('settings.generation.enableAllLabel') }}</label
            ><NSwitch
              v-model:value="draft.enabled"
              :aria-labelledby="kind + '-enable-label'"
              :disabled="!!action"
            /><span class="hint">{{ t('settings.generation.effectiveAfterSave') }}</span>
          </div>
        </fieldset>
        <aside>
          <section class="panel test-panel">
            <header>
              <h3>{{ t('settings.generation.testPanelTitle') }}</h3>
              <span v-if="tested" class="verified">{{ t('settings.generation.testPassed') }}</span>
              <span v-else-if="dirty && pendingTest" class="status pending">{{ t('settings.generation.testPending') }}</span>
            </header>
            <div :class="['media', { filled: preview }]">
              <video
                v-if="preview && video"
                :src="preview"
                :aria-label="t('settings.generation.videoPreviewAria')"
                controls
                playsinline
                preload="auto"
                @loadeddata="playable = true"
                @error="previewError"
              />
              <img
                v-else-if="preview"
                :src="preview"
                :alt="t('settings.generation.imagePreviewAlt')"
                @load="playable = true"
                @error="previewError"
              />
              <span v-else role="status">{{
                action === 'testing'
                  ? t('settings.generation.waitingForProvider')
                  : video
                    ? t('settings.generation.videoPreviewPlaceholder')
                    : t('settings.generation.imagePreviewPlaceholder')
              }}</span>
            </div>
            <p v-if="preview" class="hint preview-model">
              {{ draft.upstream_model_id }} · {{ video ? t('settings.generation.videoSpec') : 'PNG'
              }}<span v-if="!receipt && !error">{{ t('settings.generation.receiptExpired') }}</span>
            </p>
            <div class="test-actions">
              <NButton :disabled="!!action" @click="test()">{{ testLabel }}</NButton>
              <p class="hint">{{ video ? t('settings.generation.testCostHintVideo') : t('settings.generation.testCostHintImage') }}</p>
            </div>
          </section>
          <section v-if="!video" class="panel test-panel">
            <header>
              <h3>{{ t('settings.generation.editTestPanelTitle') }}</h3>
              <span v-if="editTested" class="verified">{{ t('settings.generation.testPassed') }}</span>
              <span v-else-if="pendingEditTest" class="status pending">{{ t('settings.generation.testPending') }}</span>
            </header>
            <div v-if="editPreview" class="media filled">
              <img :src="editPreview" :alt="t('settings.generation.editPreviewAlt')" @load="editLoaded = true" @error="editPreviewError" />
            </div>
            <p v-if="editPreview" class="hint preview-model">
              {{ draft.upstream_model_id }} · PNG<span v-if="!editReceipt && !error">{{ t('settings.generation.receiptExpired') }}</span>
            </p>
            <div class="test-actions">
              <NButton :disabled="!!action" @click="test(true)">
                {{ action === 'testing-edit' ? t('settings.generation.testingEdit') : editPreview ? t('settings.generation.retestEdit') : t('settings.generation.testEdit') }}
              </NButton>
              <p class="hint">{{ t('settings.generation.editTestHint') }}</p>
            </div>
          </section>
          <GenerationRecords :kind="kind" />
        </aside>
      </div>
      <footer class="panel actions">
        <span role="status" :class="{ 'save-blocked': saveBlocked }">{{ statusText }}</span>
        <div>
          <NButton :disabled="!!action || !dirty" @click="discard">{{ t('settings.generation.discardButton') }}</NButton>
          <NButton attr-type="submit" type="primary" :disabled="!!action || !dirty || saveBlocked"
            >{{ t('settings.generation.saveButton') }}</NButton
          >
        </div>
      </footer>
    </form>
  </section>
</template>

<style scoped src="./generation-settings.css"></style>
