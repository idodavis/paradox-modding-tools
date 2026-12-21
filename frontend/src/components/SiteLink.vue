<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed } from "vue";

import { useSettings } from "@/app/useSettings";
import OriginPicture from "@/components/OriginPicture.vue";
import { describePath } from "@/lib/origin";
import { rootsQuery } from "@/queries/workspace";
import type { Site } from "@internal/document";

const { site } = defineProps<{
  site: Site;
}>();

const emit = defineEmits<{
  /** The user asked for the site to be shown. */
  open: [];
}>();

const { openWorkspace } = useSettings();
const { data: roots } = useQuery(rootsQuery);

// A file is named by its origin and its relative path, and one in no root by its whole path.
const described = computed(() =>
  openWorkspace.value == null
    ? undefined
    : describePath(openWorkspace.value, roots.value ?? [], site.path),
);
const label = computed(
  () => `${described.value?.relativePath ?? site.path}:${site.range.startLineNumber}`,
);
</script>

<template>
  <span class="flex min-w-0 items-center gap-2">
    <OriginPicture
      v-if="described"
      class="max-w-32 shrink-0 text-dimmed"
      :color="described.color"
      :name="described.name"
      size="sm"
    />
    <UButton
      class="min-w-0 p-0 font-mono"
      :label="label"
      size="xs"
      :title="site.path"
      variant="link"
      @click="emit('open')"
    />
  </span>
</template>
