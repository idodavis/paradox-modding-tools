<!-- A link to a place in a file, showing its path and line. Clicking it opens the file there. -->
<script setup lang="ts">
import type { Place } from "@services/workspace/models";
import { useEditorStore } from "../stores/editor";
import OriginChip from "./OriginChip.vue";

defineProps<{
  place: Place;
  line?: number;
  column?: number;
  /** Whether it shows the file's name alone, without its folders. */
  short?: boolean;
  /** Whether it leaves out the origin's dot, where the origin is already shown. */
  plain?: boolean;
}>();

const editor = useEditorStore();
</script>

<template>
  <UButton
    :label="`${short ? place.name : place.relativePath}${line ? `:${line}` : ''}`"
    variant="link"
    size="xs"
    class="max-w-full min-w-0 p-0 font-mono"
    :ui="{ label: 'truncate' }"
    @click="editor.show(place, line ? { lineNumber: line, column: column ?? 1 } : undefined)"
  >
    <template v-if="!plain" #leading>
      <slot name="leading"><OriginChip :origin="place.origin" dot /></slot>
    </template>
  </UButton>
</template>
