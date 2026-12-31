<!-- A picker of one choice from many: the current choice, opening to a search and a grid of every choice. -->
<script setup lang="ts">
import { refDebounced } from "@vueuse/core";
import { computed, shallowRef } from "vue";

import { fileUrl, PICTURE_SIDES } from "@/lib/file";
import { matchQuery } from "@/lib/format";

/** A GalleryChoice is one choice: its value, its name, and the image file or the color that shows it. */
export interface GalleryChoice {
  value: string;
  label: string;
  /** What tells it from others of its name, shown under the name. */
  detail?: string;
  path?: string;
  color?: string;
}

const {
  choices,
  value,
  title,
  shape,
  disabled = false,
} = defineProps<{
  choices: readonly GalleryChoice[];
  /** The value of the current choice. */
  value: string;
  /** What is being chosen, in words. */
  title: string;
  /** How a choice is shown: a square texture or a color swatch. */
  shape: "square" | "swatch";
  /** Whether the choice cannot be changed. */
  disabled?: boolean;
}>();
const emit = defineEmits<{ pick: [value: string] }>();

const slots = defineSlots<{
  /** A choice's tile in place of its image or swatch, such as a texture recolored. */
  tile?: (props: { choice: GalleryChoice }) => unknown;
  /** A last cell of the grid, such as a choice of a custom color. */
  extra?: () => unknown;
}>();

const SIZES = {
  square: { preview: "size-14", tile: "aspect-square", columns: 5 },
  swatch: { preview: "size-9", tile: "h-7", columns: 6 },
};
const GAP = 8;
/** What a tile is about as high as, until it is measured. */
const TILE_HEIGHT = 80;

const isOpen = shallowRef(false);
const search = shallowRef("");
const query = refDebounced(search, 150);
const current = computed(() => choices.find((choice) => choice.value === value));
/** The choices found, and null for the last cell where there is one. */
const cells = computed(() => [
  ...choices.filter((choice) => matchQuery(query.value, choice.label, choice.value)),
  ...(slots.extra ? [null] : []),
]);
const hasDetails = computed(() => choices.some((choice) => choice.detail));
const caption = computed(() => {
  const index = choices.findIndex((choice) => choice.value === value);

  return index < 0 ? title : `${title}, ${index + 1} of ${choices.length}`;
});
</script>

<template>
  <div class="flex flex-col">
    <button
      type="button"
      class="-m-1 flex min-w-0 grow items-center gap-3 rounded-md p-1 text-start enabled:hover:bg-accented"
      :disabled="disabled"
      :aria-expanded="isOpen && !disabled"
      @click="isOpen = !isOpen"
    >
      <span
        class="shrink-0 overflow-hidden rounded-md bg-accented ring-1 ring-default"
        :class="SIZES[shape].preview"
        :style="{ background: current?.color }"
      >
        <slot v-if="current && $slots.tile" name="tile" :choice="current" />
        <img
          v-else-if="current?.path"
          :src="fileUrl(current.path, PICTURE_SIDES.picture)"
          alt=""
          class="size-full object-cover"
        />
      </span>
      <span class="flex min-w-0 flex-col gap-0.5">
        <span class="truncate text-13 font-semibold text-highlighted">{{
          current?.label ?? (value || "None")
        }}</span>
        <span v-if="current?.detail" class="truncate text-12 text-toned">{{ current.detail }}</span>
        <span class="text-12 text-dimmed">{{ caption }}</span>
      </span>
      <UIcon
        v-if="!disabled"
        name="i-lucide-chevron-down"
        class="ms-auto size-4 shrink-0 text-dimmed transition-transform"
        :class="isOpen && 'rotate-180'"
      />
    </button>
    <UCollapsible :open="isOpen && !disabled">
      <template #content>
        <div class="flex flex-col gap-2.5 pt-3">
          <UInput
            v-if="choices.length > 8"
            v-model="search"
            icon="i-lucide-search"
            size="sm"
            :placeholder="`Find one of ${choices.length}`"
          />
          <UScrollArea
            v-slot="{ item: choice }"
            :items="cells"
            :virtualize="{
              lanes: SIZES[shape].columns,
              gap: GAP,
              estimateSize: TILE_HEIGHT,
              paddingStart: 2,
              paddingEnd: 2,
            }"
            class="max-h-72 px-0.5"
          >
            <slot v-if="!choice" name="extra" />
            <button
              v-else
              :key="choice.value"
              type="button"
              class="flex w-full min-w-0 flex-col gap-1 text-start text-11 text-toned"
              :class="choice.value === value && 'text-highlighted'"
              :title="choice.detail ? `${choice.label}\n${choice.detail}` : choice.label"
              @click="emit('pick', choice.value)"
            >
              <span
                class="block w-full overflow-hidden rounded-md bg-accented"
                :class="[
                  SIZES[shape].tile,
                  choice.value === value ? 'ring-2 ring-primary' : 'ring-1 ring-default',
                ]"
                :style="{ background: choice.color }"
              >
                <slot name="tile" :choice="choice">
                  <img
                    v-if="choice.path"
                    :src="fileUrl(choice.path, PICTURE_SIDES.picture)"
                    alt=""
                    loading="lazy"
                    class="size-full object-cover"
                  />
                </slot>
              </span>
              <span class="flex flex-col">
                <span class="truncate">{{ choice.label }}</span>
                <!-- Every tile keeps the line, or tiles of two heights would leave their rows. -->
                <span v-if="hasDetails" class="h-4 truncate text-dimmed">{{ choice.detail }}</span>
              </span>
            </button>
          </UScrollArea>
        </div>
      </template>
    </UCollapsible>
  </div>
</template>
