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
  /** The path of its thumbnail, and "" where it has none, which draws a dot. */
  picture?: string;
  /** Its origin color, and "" for a mod that is in no workspace yet. */
  color?: string;
  size?: "sm" | "md" | "lg";
  /** Whether the name stands beside the picture. Without it, the name is the picture's title. */
  hasName?: boolean;
}>();

// How large a picture is drawn, and the side its image is asked at, which is twice that.
const PICTURE_SIZES = {
  sm: { box: "size-4 rounded-xs", fit: 32 },
  md: { box: "size-6 rounded-chip", fit: 48 },
  lg: { box: "size-9 rounded-md", fit: 72 },
};

const { readSetting } = useSettings();
const cssColor = computed(() => (color === "" ? undefined : writeCssColor(color)));
const markColor = computed(() =>
  readSetting(SettingKey.ModColorsSetting, true) ? cssColor.value : undefined,
);
const nameColor = computed(() =>
  readSetting(SettingKey.ModNamesSetting, false) ? cssColor.value : undefined,
);
</script>

<template>
  <span class="inline-flex min-w-0 items-center gap-2" :title="hasName ? undefined : name">
    <span class="flex shrink-0 items-center justify-center" :class="PICTURE_SIZES[size].box">
      <img
        v-if="picture"
        alt=""
        class="size-full border border-accented object-cover"
        :class="PICTURE_SIZES[size].box"
        :src="toFileAddress(picture, PICTURE_SIZES[size].fit)"
        :style="{ borderColor: markColor }"
      />
      <span v-else class="size-2 rounded-full bg-accented" :style="{ background: markColor }" />
    </span>
    <span v-if="hasName" class="truncate" :style="{ color: nameColor }">{{ name }}</span>
  </span>
</template>
