<script setup lang="ts">
import { computed } from "vue";

import { useSettings } from "@/app/useSettings";
import { SettingKey } from "@services/app";

const { color } = defineProps<{
  /** The origin color, as CSS draws it, and "" for none. */
  color: string;
}>();

const { readSetting } = useSettings();
// The dot is grey where the mods' colors are turned off, as OriginPicture's mark is.
const shownColor = computed(
  () => (readSetting<boolean>(SettingKey.ModColorsSetting) && color) || undefined,
);
</script>

<template>
  <span class="size-2 shrink-0 rounded-full bg-accented" :style="{ background: shownColor }" />
</template>
