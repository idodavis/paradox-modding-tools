<script setup lang="ts">
import { computed } from "vue";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import OriginPicture from "@/components/OriginPicture.vue";
import type { Site } from "@internal/document";

const { site } = defineProps<{
  site: Site;
}>();

const emit = defineEmits<{
  /** The user asked for the site to be shown. */
  open: [];
}>();

const { describePath } = useOpenedWorkspace();

// A file is named by its origin and its relative path, and one in no root by its whole path.
const described = computed(() => describePath(site.path));
const label = computed(
  () => `${described.value?.relativePath ?? site.path}:${site.range.startLineNumber}`,
);
</script>

<template>
  <span class="flex min-w-0 items-center gap-2">
    <OriginPicture
      v-if="described"
      class="shrink-0 text-dimmed"
      :color="described.color"
      :name="described.name"
      size="sm"
    />
    <UButton
      class="min-w-0 p-0 font-mono"
      color="secondary"
      :label="label"
      size="xs"
      :title="site.path"
      variant="link"
      @click="emit('open')"
    />
  </span>
</template>
