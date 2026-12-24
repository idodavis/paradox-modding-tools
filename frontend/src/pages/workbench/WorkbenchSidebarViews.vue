<script setup lang="ts">
import { useWorkbenchStore } from "@/stores/workbench";
import type { SidebarView } from "@/stores/workbench";

const workbenchStore = useWorkbenchStore();

/** A view of the sidebar, which its button shows, and folds where it is the one shown. */
interface SidebarViewButton {
  name: SidebarView;
  label: string;
  iconName: string;
}

const SIDEBAR_VIEWS: SidebarViewButton[] = [
  { name: "explorer", label: "Explorer", iconName: "i-lucide-files" },
  { name: "search", label: "Search", iconName: "i-lucide-search" },
  { name: "sourceControl", label: "Source control", iconName: "i-lucide-git-compare" },
];
</script>

<template>
  <!-- The view the sidebar shows stays pressed while the sidebar is folded too. -->
  <UTooltip v-for="view in SIDEBAR_VIEWS" :key="view.name" :text="view.label">
    <UToggle
      :aria-label="view.label"
      :icon="view.iconName"
      :model-value="workbenchStore.sidebarView === view.name"
      square
      :ui="{ leadingIcon: 'size-5' }"
      @update:model-value="workbenchStore.toggleSidebarView(view.name)"
    />
  </UTooltip>
</template>
