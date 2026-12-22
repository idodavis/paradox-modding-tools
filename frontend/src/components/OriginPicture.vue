<script setup lang="ts">
import { computed } from "vue";

import { useSettings } from "@/app/useSettings";
import { writeCssColor } from "@/lib/color";
import { toFileAddress } from "@/queries/workspace";
import { SettingKey } from "@services/app";

const {
  name,
  picture = "",
  color = "",
  size = "md",
  hasName = true,
} = defineProps<{
  /** The name of the mod, or of the game. */
  name: string;
  /** The path of its thumbnail, and "" where it has none, which draws an empty picture. */
  picture?: string;
  /** Its origin color, and "" for a mod that is in no workspace yet. */
  color?: string;
  size?: "sm" | "md" | "lg";
  /** Whether the name stands beside the picture. Without it, the name is the picture's title. */
  hasName?: boolean;
}>();

// How large a picture is drawn, and the side its image is asked at, which is twice that.
const PICTURE_SIZES = {
  sm: { box: "size-4.5 rounded-sm", fit: 36 },
  md: { box: "size-6 rounded-chip", fit: 48 },
  lg: { box: "size-9 rounded-md", fit: 72 },
};

const { readSetting } = useSettings();
const cssColor = computed(() => (color === "" ? undefined : writeCssColor(color)));
const markColor = computed(() =>
  readSetting(SettingKey.ModColorsSetting) ? cssColor.value : undefined,
);
const nameColor = computed(() =>
  readSetting(SettingKey.ModNamesSetting) ? cssColor.value : undefined,
);
</script>

<template>
  <span class="inline-flex min-w-0 items-center gap-2" :title="hasName ? undefined : name">
    <img
      v-if="picture"
      alt=""
      class="shrink-0 border border-accented object-cover"
      :class="PICTURE_SIZES[size].box"
      :src="toFileAddress(picture, PICTURE_SIZES[size].fit)"
      :style="{ borderColor: markColor }"
    />
    <span
      v-else
      class="flex shrink-0 items-center justify-center border border-accented bg-accented text-dimmed"
      :class="PICTURE_SIZES[size].box"
      :style="{ borderColor: markColor }"
    >
      <UIcon class="size-3/5" name="i-lucide-image" />
    </span>
    <span v-if="hasName" class="truncate" :style="{ color: nameColor }">{{ name }}</span>
  </span>
</template>
