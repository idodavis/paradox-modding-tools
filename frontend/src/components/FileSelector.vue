<!-- A file or folder picker: the chosen path in a field, with a button that opens the system dialog. -->
<script lang="ts">
import { Dialogs } from "@wailsio/runtime";

import { FindDialogFolder } from "@services/app/service";

/** IMAGES lists the file patterns of the picture files a picker offers. */
export const IMAGES = ["*.png", "*.jpg", "*.jpeg", "*.gif", "*.webp"];

/**
 * pickPath asks for a file or a folder to replace the given path. The system's dialog opens there, or in the closest
 * folder above it that is on disk.
 */
export async function pickPath(
  path: string,
  options: Dialogs.OpenFileDialogOptions & { AllowsMultipleSelection?: false },
): Promise<string> {
  return Dialogs.OpenFile({ ...options, Directory: await FindDialogFolder(path) });
}
</script>

<script setup lang="ts">
const path = defineModel<string>("path", { default: "" });
const { filter, folder = false } = defineProps<{ filter: string[]; folder?: boolean }>();

/** findPath opens the system dialog and keeps the path it returns. A cancelled dialog leaves the path as it was. */
async function findPath(): Promise<void> {
  const selection = await pickPath(path.value, {
    CanChooseFiles: !folder,
    CanChooseDirectories: folder,
    Filters: folder ? [] : [{ DisplayName: "Files", Pattern: filter.join(";") }],
  });
  if (selection) path.value = selection;
}
</script>

<template>
  <div class="flex min-w-0 items-center gap-2">
    <slot :browse="findPath">
      <UInput :model-value="path" readonly class="min-w-0 flex-1 font-mono" />
      <UButton label="Browse" @click="findPath" />
    </slot>
  </div>
</template>
