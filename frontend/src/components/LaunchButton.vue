<script setup lang="ts">
import type { ButtonProps, DropdownMenuItem } from "@nuxt/ui";
import { computed } from "vue";

const {
  launches,
  label = "",
  size = undefined,
  color = "primary",
  disabled = false,
  isBare = false,
} = defineProps<{
  /** The ways to launch, the first of which the button does. */
  launches: readonly (DropdownMenuItem & { when: () => boolean })[];
  /** The words on the button. Without them it is the icon alone. */
  label?: string;
  size?: ButtonProps["size"];
  /** Neutral where another button is the page's main one. */
  color?: "primary" | "neutral";
  disabled?: boolean;
  /** Draws it as an item of the status bar, with its menu above it. */
  isBare?: boolean;
}>();

const shown = computed(() => launches.filter((command) => command.when()));
const isOff = computed(() => disabled || !shown.value.length);
/** What the button and its arrow share. */
const shared = computed(() =>
  isBare
    ? ({ variant: "ghost", size: "xs", class: "h-5 px-0.5" } as const)
    : ({ variant: color === "primary" ? "solid" : "outline", color, size } as const),
);
</script>

<template>
  <UFieldGroup :size="shared.size">
    <UTooltip text="Launch the game in debug mode">
      <UButton
        v-bind="shared"
        :label="label"
        icon="i-lucide-play"
        aria-label="Launch the game"
        :disabled="isOff"
        @click="shown[0]?.onSelect?.($event)"
      />
    </UTooltip>
    <UDropdownMenu
      :items="shown"
      :content="{ side: isBare ? 'top' : 'bottom', align: isBare ? 'start' : 'end' }"
    >
      <UTooltip text="More ways to launch">
        <UButton
          v-bind="shared"
          :icon="isBare ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
          square
          aria-label="More ways to launch"
          :disabled="isOff"
        />
      </UTooltip>
    </UDropdownMenu>
  </UFieldGroup>
</template>
