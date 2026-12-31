<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { useTemplateRef, watchPostEffect } from "vue";

import { coatQuery } from "@/queries/visual";

import { drawCoat, TILE } from "./coat";

const { path, coatKey } = defineProps<{
  /** The path of the coat's file. */
  path: string;
  coatKey: string;
}>();

const canvas = useTemplateRef("canvas");
const { data: coat } = useQuery(() => coatQuery({ path, key: coatKey, picks: {} }));
watchPostEffect(() => {
  if (canvas.value && coat.value) void drawCoat(canvas.value, coat.value, TILE);
});
</script>

<template>
  <canvas ref="canvas" class="size-full object-contain" />
</template>
