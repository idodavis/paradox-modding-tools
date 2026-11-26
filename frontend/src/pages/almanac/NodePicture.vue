<!-- A node's picture: the game's image, a tinted picture as a shape in the text color, else the icon of what it is. -->
<script lang="ts">
import { Type } from "@internal/lang/models";
import type { Node } from "@services/almanac/models";

/** A Look is how the nodes of one display are drawn in an event's canvas. */
export type Look = { shape: "frame" | "toast" | "pill"; filled: boolean; color: string; icon: string };

const EVENT: Look = { shape: "frame", filled: false, color: "var(--kind-event)", icon: "i-lucide-app-window" };
/** LOOKS holds the look of each display Go names, each in its family's color. */
export const LOOKS: Record<string, Look> = {
  window: EVENT,
  hidden: EVENT,
  message: { shape: "toast", filled: false, color: "var(--kind-on-action)", icon: "i-lucide-message-square" },
  on_action: { shape: "pill", filled: true, color: "var(--kind-on-action)", icon: "i-lucide-timer" },
  decision: { shape: "pill", filled: false, color: "var(--kind-decision)", icon: "i-lucide-gavel" },
  effect: { shape: "pill", filled: false, color: "var(--kind-effect)", icon: "i-lucide-zap" },
};
/** QUIET is the look of a node of an event's canvas with no display. */
export const QUIET: Look = { shape: "pill", filled: false, color: "var(--fg-3)", icon: "i-lucide-box" };
/** HIDDEN is the display of an event the player never sees. */
export const HIDDEN = "hidden";

/** TYPE_ICONS holds the icon of each type of definition, shown where it has no picture. */
export const TYPE_ICONS: Record<string, string> = {
  [Type.TypeGood]: "i-lucide-package",
  [Type.TypeGoodCategory]: "i-lucide-boxes",
  [Type.TypeBuilding]: "i-lucide-factory",
  [Type.TypeProductionMethod]: "i-lucide-cog",
  [Type.TypeProductionMethodGroup]: "i-lucide-layers",
  [Type.TypeTechnology]: "i-lucide-lightbulb",
  [Type.TypeEvent]: "i-lucide-app-window",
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
 * FILLED holds the types whose pictures fill their box, cropped: an event's scene and a CK3 innovation's 3:2
 * painting. Vic3's and EU5's technology pictures are square, so filling changes nothing for them.
 */
const FILLED: string[] = [Type.TypeEvent, Type.TypeTechnology];
/** MASK draws a picture the game tints as a shape in the text's color. */
const MASK = { maskSize: "contain", maskRepeat: "no-repeat", maskPosition: "center" };

/** labelOf returns what a node is called: its title, else its name. */
export function labelOf(node: Pick<Node, "title" | "name">): string {
  return node.title || node.name;
}

/** tintOf returns the color of a family of kinds, undefined for no family. */
export function tintOf(family: string | undefined): string | undefined {
  return family ? `var(--kind-${family.replace("_", "-")})` : undefined;
}
</script>

<script setup lang="ts">
import { computed } from "vue";

import { fileUrl, PICTURE_SIDES } from "../../queries";

const { node, side = PICTURE_SIDES.icon } = defineProps<{
  node: Pick<Node, "picture" | "silhouette" | "type" | "display" | "family">;
  /** The longest side the picture is drawn at, in CSS pixels. */
  side?: number;
}>();

const url = computed(() => (node.picture ? fileUrl(node.picture, side) : ""));
const look = computed(() => LOOKS[node.display ?? ""]);
const icon = computed(() => {
  if (node.display === HIDDEN) return "i-lucide-eye-off";
  return look.value?.icon ?? TYPE_ICONS[node.type ?? ""] ?? FAMILY_ICONS[node.family ?? ""] ?? QUIET.icon;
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
    :class="look || FILLED.includes(node.type ?? '') ? 'rounded-xs object-cover' : 'object-contain'"
  />
  <span
    v-else
    class="flex shrink-0 items-center justify-center text-(--fg-3)"
    :style="{ color: look?.color ?? tintOf(node.family) }"
  >
    <UIcon :name="icon" class="size-3/5" />
  </span>
</template>
