<script setup lang="ts">
import { computed } from "vue";

const { boxes, selected, hovered } = defineProps<{
  /** The box of each layer on the picture, by the layer's position. */
  boxes: Map<number, DOMRect>;
  selected: number | null;
  hovered: number | null;
}>();

const DISPLAYS = {
  hovered: { outline: "dashed var(--link)", offset: 0, badge: "bg-(--link) text-(--bg-0)" },
  selected: {
    outline: "solid var(--accent)",
    offset: 2,
    badge: "bg-(--accent) text-(--accent-ink)",
  },
};

const marks = computed(() => {
  const hoveredBox = hovered === selected ? undefined : boxes.get(hovered ?? -1);
  const selectedBox = boxes.get(selected ?? -1);

  return [
    ...(hoveredBox ? [{ ...DISPLAYS.hovered, key: "hovered", box: hoveredBox }] : []),
    ...(selectedBox ? [{ ...DISPLAYS.selected, key: "selected", box: selectedBox }] : []),
  ];
});
</script>

<template>
  <div class="pointer-events-none absolute inset-0">
    <template v-for="mark in marks" :key="mark.key">
      <div
        class="absolute"
        :style="{
          left: `${mark.box.x}px`,
          top: `${mark.box.y}px`,
          width: `${mark.box.width}px`,
          height: `${mark.box.height}px`,
          outline: `calc(1.5px / var(--zoom, 1)) ${mark.outline}`,
          outlineOffset: `calc(${mark.offset}px / var(--zoom, 1))`,
        }"
      />
      <span
        class="absolute flex h-4.5 origin-bottom-left items-center rounded px-1.5 font-mono text-11 leading-none whitespace-nowrap"
        :class="mark.badge"
        :style="{
          left: `${mark.box.x}px`,
          top: `${mark.box.y}px`,
          transform: 'translateY(-100%) scale(calc(1 / var(--zoom, 1)))',
        }"
      >
        {{ Math.round(mark.box.width) }} × {{ Math.round(mark.box.height) }}
      </span>
    </template>
  </div>
</template>
