<script setup lang="ts">
import { useWorkbenchStore } from "@/stores/workbench";

const workbenchStore = useWorkbenchStore();

/** A view of the sidebar, which its button shows, and folds where it is the one shown. */
interface SidebarView {
  name: string;
  label: string;
  iconName: string;
}

const SIDEBAR_VIEWS: SidebarView[] = [
  { name: "explorer", label: "Explorer", iconName: "i-lucide-files" },
  { name: "search", label: "Search", iconName: "i-lucide-search" },
];

function isViewShown(name: string) {
  return workbenchStore.sidebarView === name && !workbenchStore.isSidebarFolded;
}
</script>

<template>
  <UButton
    v-for="view in SIDEBAR_VIEWS"
    :key="view.name"
    :aria-label="view.label"
    :aria-pressed="isViewShown(view.name)"
    class="aria-pressed:bg-(--accent-soft) aria-pressed:text-primary"
    color="neutral"
    :icon="view.iconName"
    :title="view.label"
    variant="ghost"
    @click="workbenchStore.toggleSidebarView(view.name)"
  />
</template>
