<script lang="ts">
import type { Node } from "@services/almanac/models";

/** A Look is how the nodes of one display are drawn in an event's canvas. */
export interface Look {
  shape: "frame" | "toast" | "pill";
  filled: boolean;
  color: string;
  icon: string;
}

const EVENT: Look = {
  shape: "frame",
  filled: false,
  color: "var(--kind-event)",
  icon: "i-lucide-app-window",
};
/** LOOKS holds the look of each display Go names, each in its family's color. */
export const LOOKS: Record<string, Look> = {
  window: EVENT,
  hidden: EVENT,
  message: {
    shape: "toast",
    filled: false,
    color: "var(--kind-on-action)",
    icon: "i-lucide-message-square",
  },
  on_action: {
    shape: "pill",
    filled: true,
    color: "var(--kind-on-action)",
    icon: "i-lucide-timer",
  },
  decision: { shape: "pill", filled: false, color: "var(--kind-decision)", icon: "i-lucide-gavel" },
  effect: { shape: "pill", filled: false, color: "var(--kind-effect)", icon: "i-lucide-zap" },
};
/** QUIET is the look of a node of an event's canvas with no display. */
export const QUIET: Look = {
  shape: "pill",
  filled: false,
  color: "var(--fg-3)",
  icon: "i-lucide-box",
};
/** HIDDEN is the display of an event the player never sees. */
export const HIDDEN = "hidden";

/** KIND_ICONS holds the icon of each kind of definition, shown where it has no picture. */
const KIND_ICONS: Record<string, string> = {
  good: "i-lucide-package",
  good_category: "i-lucide-boxes",
  building: "i-lucide-factory",
  production_method: "i-lucide-cog",
  production_method_group: "i-lucide-layers",
  technology: "i-lucide-lightbulb",
  event: "i-lucide-app-window",
};
/** FAMILY_ICONS holds the icon of each family of kinds, shown for a kind with no icon of its own. */
const FAMILY_ICONS: Record<string, string> = {
  event: "i-lucide-app-window",
  on_action: "i-lucide-timer",
  effect: "i-lucide-zap",
  trigger: "i-lucide-list-checks",
  decision: "i-lucide-mouse-pointer-click",
  text: "i-lucide-text",
  place: "i-lucide-map-pin",
  economy: "i-lucide-factory",
  technology: "i-lucide-lightbulb",
  politics: "i-lucide-flag",
  story: "i-lucide-target",
};

/**
 * FILLED holds the kinds whose pictures fill their box, cropped: an event's scene and a CK3 innovation's 3:2
 * painting. Vic3's and EU5's technology pictures are square, so filling changes nothing for them.
 */
const FILLED = ["event", "technology"];
/** MASK draws a picture the game tints as a shape in the text's color. */
const MASK = { maskSize: "contain", maskRepeat: "no-repeat", maskPosition: "center" };

/** labelOf returns what a node is called: its title, else its key. */
export function labelOf(node: Pick<Node, "title" | "key">): string {
  return node.title || node.key;
}

/** tintOf returns the color of a family of kinds, undefined for no family. */
export function tintOf(family: string | undefined): string | undefined {
  return family ? `var(--kind-${family.replace("_", "-")})` : undefined;
}
</script>

<script setup lang="ts">
import { computed } from "vue";

import { fileUrl, PICTURE_SIDES } from "@/lib/file";

const { node, side = PICTURE_SIDES.icon } = defineProps<{
  node: Pick<Node, "picture" | "silhouette" | "kind" | "display" | "family">;
  /** The longest side the picture is drawn at, in CSS pixels. */
  side?: number;
}>();

const url = computed(() => (node.picture ? fileUrl(node.picture, side) : ""));
const look = computed(() => LOOKS[node.display ?? ""]);
const icon = computed(() => {
  if (node.display === HIDDEN) return "i-lucide-eye-off";

  return (
    look.value?.icon ?? KIND_ICONS[node.kind ?? ""] ?? FAMILY_ICONS[node.family ?? ""] ?? QUIET.icon
  );
});
</script>

<template>
  <span
    v-if="node.picture && node.silhouette"
    class="block shrink-0 bg-(--fg-1)"
    :style="{ ...MASK, maskImage: `url('${url}')` }"
  />
  <img
    v-else-if="node.picture"
    :src="url"
    alt=""
    class="shrink-0"
    :class="look || FILLED.includes(node.kind ?? '') ? 'rounded-xs object-cover' : 'object-contain'"
  />
  <span
    v-else
    class="flex shrink-0 items-center justify-center text-(--fg-3)"
    :style="{ color: look?.color ?? tintOf(node.family) }"
  >
    <UIcon :name="icon" class="size-3/5" />
  </span>
</template>
