<!-- A mod's picture: its thumbnail, or its initials on its color when it has none. -->
<script setup lang="ts">
import { computed } from "vue";
import type { AvatarProps } from "@nuxt/ui";

import { fileUrl } from "@/lib/file";
import { useWorkspaceStore } from "@/stores/workspace";
import type { Mod } from "@services/workspace/models";

const { mod, size = "sm" } = defineProps<{ mod: Mod; size?: AvatarProps["size"] }>();

const workspace = useWorkspaceStore();
const color = computed(() => workspace.markColor(mod.id, mod.color));
</script>

<template>
  <UAvatar
    :src="mod.thumbnail ? fileUrl(mod.thumbnail) : undefined"
    :alt="mod.descriptor.name"
    :size="size"
    class="rounded-md border"
    :ui="{
      image: 'rounded-md object-cover',
      fallback: ['font-semibold', workspace.isColored() ? 'text-inverted' : 'text-highlighted'],
    }"
    :style="{ background: color, borderColor: color }"
  />
</template>
