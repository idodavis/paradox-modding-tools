<script setup lang="ts">
import { useQuery } from "@pinia/colada";

import OriginChip from "@/components/OriginChip.vue";
import { nameOf } from "@/lib/file";
import { placeQuery } from "@/queries/workspace";
import { useWorkspaceStore } from "@/stores/workspace";
import type { Place } from "@services/workspace/models";

const { path } = defineProps<{
  /** The file's path, of which the name shows before the workspace is open. */
  path: string;
}>();
const emit = defineEmits<{ open: [place: Place] }>();

const workspace = useWorkspaceStore();
const { data: place } = useQuery(() => ({ ...placeQuery(path), enabled: workspace.isOpen() }));
</script>

<template>
  <UButton
    block
    variant="ghost"
    color="neutral"
    class="h-7.5 justify-start"
    :disabled="!place || place.missing"
    @click="place && emit('open', place)"
  >
    <OriginChip v-if="place?.origin" :origin="place.origin" dot />
    <UIcon v-else name="i-lucide-file" class="size-3 shrink-0 text-dimmed" />
    <span class="truncate">{{ nameOf(path) }}</span>
    <UIcon v-if="place?.readOnly" name="i-lucide-lock" class="size-3 shrink-0 text-dimmed" />
    <span v-if="place?.missing" class="ms-auto text-12 text-error">File not found</span>
    <span v-else class="ms-auto truncate font-mono text-12 text-dimmed">{{ place?.folder }}</span>
  </UButton>
</template>
