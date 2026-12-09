<script setup lang="ts">
import type { PublishedArtifact } from '../api/tasks';
import { useI18n } from '../i18n';
import { formatArtifactSize } from '../utils/artifact-preview';

const { t } = useI18n();
const props = defineProps<{ workspace: string; files: PublishedArtifact[]; taskId?: string; canRevise?: boolean }>();
const emit = defineEmits<{ revise: [id: string] }>();

function displayName(file: PublishedArtifact) {
  if (/^[a-f\d]{8}(-[a-f\d]{4}){3}-[a-f\d]{12}\.(png|jpe?g|mp4)$/i.test(file.name)) {
    return file.media_type === 'video/mp4'
      ? t('chat.artifact.media.mp4')
      : file.media_type === 'image/png'
        ? t('chat.artifact.media.png')
        : t('chat.artifact.media.jpeg');
  }
  return file.name;
}
function url(file: PublishedArtifact) {
  const owner = props.taskId
    ? '/tasks/' + encodeURIComponent(props.taskId)
    : '/sessions/' + encodeURIComponent(file.session_id);
  return '/api/v1/workspaces/' + encodeURIComponent(props.workspace) + owner
    + '/artifacts/' + encodeURIComponent(file.artifact_id) + '/content';
}
</script>

<template>
  <ul class="published-artifacts" :aria-label="t('chat.artifact.publishedListAria')">
    <li v-for="file in files" :key="file.artifact_id">
      <a v-if="file.media_type === 'image/png' || file.media_type === 'image/jpeg'" :href="url(file)" target="_blank" rel="noopener">
        <img :src="url(file)" :alt="file.name" loading="lazy" />
      </a>
      <video v-else-if="file.media_type === 'video/mp4'" :src="url(file)" :aria-label="file.name" controls preload="metadata" playsinline />
      <div class="file-row">
        <span>
          <strong :title="file.name">{{ displayName(file) }}</strong>
          <small>{{ formatArtifactSize(file.size_bytes) }}</small>
        </span>
        <a :href="url(file) + '?download=1'" :download="file.name">{{ t('common.action.download') }}</a>
        <button v-if="canRevise" type="button" @click="emit('revise', file.artifact_id)">{{ t('chat.artifact.reviseFromVersion') }}</button>
      </div>
    </li>
  </ul>
</template>

<style scoped>
.published-artifacts{list-style:none;margin:10px 0;padding:0;display:grid;gap:10px}
li{min-width:0;overflow:hidden;border:1px solid var(--id-border-subtle);border-radius:9px}
img,video{display:block;max-width:100%;max-height:360px;object-fit:contain;aspect-ratio:16/9;margin:auto;background:var(--id-bg-subtle)}
.file-row{display:flex;align-items:center;flex-wrap:wrap;gap:12px;padding:9px 12px}
.file-row span{margin-right:auto;min-width:0;overflow-wrap:anywhere}small{display:block;color:var(--id-text-muted)}
.file-row a,button{color:var(--id-accent-primary);font:inherit;font-size:12px;background:none;border:0;cursor:pointer}
</style>
