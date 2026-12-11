<script setup lang="ts">
import { useI18n } from '../i18n';
const { t } = useI18n();
const props = defineProps<{
  workspace: string;
  task: string;
  videos: { id: string; name: string }[];
}>();
function content(id: string) {
  return (
    "/api/v1/workspaces/" +
    encodeURIComponent(props.workspace) +
    "/tasks/" +
    encodeURIComponent(props.task) +
    "/artifacts/" +
    encodeURIComponent(id) +
    "/content"
  );
}
</script>
<template>
  <figure v-for="video in videos" :key="video.id" class="published-video">
    <video
      controls
      playsinline
      preload="metadata"
      :aria-label="video.name"
      :src="content(video.id)"
    />
    <figcaption>
      <a :href="content(video.id) + '?download=1'" :download="video.name"
        >{{ t('chat.artifact.downloadVideo', { name: video.name }) }}</a
      >
    </figcaption>
  </figure>
</template>
<style scoped>
.published-video {
  margin: 12px 0;
  min-width: 0;
}
.published-video video {
  display: block;
  width: 100%;
  max-width: 40rem;
  max-height: 24rem;
  background: #141416;
  border-radius: 14px;
  box-shadow: 0 0 0 0.5px rgba(28, 28, 28, 0.12);
}
.published-video figcaption {
  margin-top: 7px;
  font-size: 12px;
  color: var(--gb-text-tertiary, var(--id-text-muted));
  overflow-wrap: anywhere;
}
</style>
