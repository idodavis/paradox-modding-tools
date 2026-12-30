<!-- A side panel of tabs: a row of tabs over the open one, which folds to a rail of their icons. -->
<script setup lang="ts" generic="T extends { label: string; value: string; icon?: string }">
const { collapsed = false, tabsHeight = 2.25 } = defineProps<{
  tabs: T[];
  /** The value of the open tab. */
  shown: string;
  /** Whether the panel is folded to its rail of tab icons. */
  collapsed?: boolean;
  /** The height in rem of the row of tabs, so that its border meets the one of the bar beside the panel. */
  tabsHeight?: number;
}>();
const emit = defineEmits<{ choose: [value: string] }>();
defineSlots<{
  /** A tab drawn by a picture of its own, for a tab with no icon. */
  icon?(props: { tab: T }): unknown;
  /** Buttons at the end of the row of tabs, while the panel is open. */
  actions?(): unknown;
  default?(): unknown;
}>();

/** The size of a tab's icon or picture: larger in the rail, as in VS Code's activity bar. */
const ICON = { open: "size-4.5", rail: "size-6" };

/**
 * isNamed reports whether a tab shows its name: one drawn by a game's picture does in the open panel, since the
 * picture does not say what the tab holds. Where the names do not fit on one row, the pictures stand alone.
 */
function isNamed(tab: T): boolean {
  return !collapsed && !tab.icon;
}
</script>

<template>
  <aside class="flex min-h-0 min-w-0 flex-1 flex-col border-e border-default bg-muted">
    <div
      class="flex shrink-0 items-center gap-0.5"
      :class="
        collapsed ? 'flex-col px-1 py-1.5' : '@container/tabs border-b border-default px-1.5 py-0.5'
      "
      :style="!collapsed && { minHeight: `${tabsHeight}rem` }"
    >
      <UTooltip
        v-for="tab in tabs"
        :key="tab.value"
        :text="tab.label"
        :content="{ side: 'right' }"
        :disabled="isNamed(tab)"
      >
        <UButton
          :icon="tab.icon"
          :label="isNamed(tab) ? tab.label : undefined"
          :square="!isNamed(tab)"
          :ui="{
            leadingIcon: collapsed ? ICON.rail : ICON.open,
            label: '@max-[20rem]/tabs:hidden',
          }"
          :aria-label="tab.label"
          :color="shown === tab.value ? 'primary' : 'neutral'"
          :variant="shown === tab.value ? 'soft' : 'ghost'"
          :class="isNamed(tab) && 'min-w-0 grow justify-center gap-1 self-stretch px-1.5 text-12'"
          @click="emit('choose', tab.value)"
        >
          <template v-if="!tab.icon" #leading>
            <span :class="collapsed ? ICON.rail : ICON.open" class="grid shrink-0"
              ><slot name="icon" :tab="tab"
            /></span>
          </template>
        </UButton>
      </UTooltip>
      <div v-if="!collapsed" class="ms-auto flex items-center gap-0.5"><slot name="actions" /></div>
    </div>
    <slot v-if="!collapsed" />
  </aside>
</template>
