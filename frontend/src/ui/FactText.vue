<!-- Shows a sentence's segments, each fact in its own style. A fact named again shows as plain text. -->
<script setup lang="ts">
import { computed } from "vue";

import { useWorkspaceStore, VANILLA } from "@/stores/workspace";
import type { SentenceSegment } from "@internal/facts/models";

const { segments = [] } = defineProps<{ segments?: readonly SentenceSegment[] | null }>();

const workspace = useWorkspaceStore();
/** The text color of the game's and each mod's name. */
const modColors = computed(
  () =>
    new Map(
      [VANILLA, ...workspace.listMods().map((mod) => mod.id)].map((origin) => [
        workspace.originName(origin),
        workspace.originTextColor(origin),
      ]),
    ),
);

/**
 * drawn holds each segment with its style: plain for a fact shown before, a mod in its color with the 's after it, a
 * path split into folder and file, and code split after each underscore, where its line may break.
 */
const drawn = computed(() => {
  const keys = new Set<string>();
  const styled = (segments ?? []).map((segment) => {
    const key = `${segment.style}:${segment.text}`;
    const style = keys.has(key) ? "" : segment.style;
    keys.add(key);

    return { text: segment.text, style };
  });

  return styled.map(({ text, style }, index) => {
    const gainsPossessive = style === "mod" && !!styled[index + 1]?.text.startsWith("'s");
    const losesPossessive = styled[index - 1]?.style === "mod" && text.startsWith("'s");
    const fileStart = style === "path" ? text.lastIndexOf("/") + 1 : 0;

    return {
      text: (losesPossessive ? text.slice(2) : text) + (gainsPossessive ? "'s" : ""),
      style,
      color: style === "mod" ? modColors.value.get(text) : undefined,
      folder: text.slice(0, fileStart),
      file: text.slice(fileStart),
      pieces: text.split(/(?<=_)/),
    };
  });
});
</script>

<template>
  <template v-for="(segment, index) in drawn" :key="index">
    <b
      v-if="segment.style === 'mod' || segment.style === 'count'"
      class="font-semibold text-highlighted tabular-nums"
      :style="segment.color ? { color: segment.color } : undefined"
      >{{ segment.text }}</b
    >
    <code
      v-else-if="segment.style === 'code'"
      class="rounded-sm bg-elevated box-decoration-clone px-1 py-px font-mono text-[0.88em] wrap-anywhere text-default"
      ><template v-for="(piece, at) in segment.pieces" :key="at">{{ piece }}<wbr /></template
    ></code>
    <span
      v-else-if="segment.style === 'path'"
      class="font-mono text-[0.92em] wrap-anywhere text-dimmed"
      >{{ segment.folder
      }}<span class="font-medium text-highlighted">{{ segment.file }}</span></span
    >
    <template v-else>{{ segment.text }}</template>
  </template>
</template>
