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
.published-artifacts {
  list-style: none;
  margin: 10px 0;
  padding: 0;
  display: grid;
  gap: 10px;
}
li {
  min-width: 0;
  overflow: hidden;
  border: 0;
  border-radius: 14px;
  background: var(--gb-bg-elevated, var(--id-bg-surface));
  box-shadow: var(--gb-shadow-card, 0 0 0 0.5px rgba(28, 28, 28, 0.09), 0 1px 4px rgba(28, 28, 28, 0.04));
}
img, video {
  display: block;
  max-width: 100%;
  max-height: 360px;
  object-fit: contain;
  aspect-ratio: 16 / 9;
  margin: auto;
  background: var(--gb-bg-quaternary, rgba(28, 28, 28, 0.04));
}
.file-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 10px 12px;
  border-top: 1px solid var(--gb-border-quaternary, rgba(28, 28, 28, 0.06));
}
.file-row span {
  margin-right: auto;
  min-width: 0;
  overflow-wrap: anywhere;
}
.file-row strong {
  font-size: 13px;
  font-weight: 500;
  color: var(--gb-text-primary, var(--id-text-primary));
}
small {
  display: block;
  font-size: 11.5px;
  color: var(--gb-text-tertiary, var(--id-text-muted));
}
.file-row a,
.file-row button {
  color: var(--gb-text-primary, #1C1C1C);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
  background: var(--gb-bg-secondary, rgba(28, 28, 28, 0.06));
  border: 0;
  border-radius: 9999px;
  padding: 4px 10px;
  text-decoration: none;
  cursor: pointer;
  transition: background-color 140ms ease;
}
.file-row a:hover,
.file-row button:hover {
  background: var(--gb-bg-secondary-hover, rgba(28, 28, 28, 0.11));
}
</style>
