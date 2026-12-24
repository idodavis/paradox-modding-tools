import { useOverlay } from "@nuxt/ui/composables";
import { Dialogs } from "@wailsio/runtime";

import ConfirmDialog from "@/components/ConfirmDialog.vue";
import { Service } from "@services/app";

/**
 * Asks the user for a folder or a file by the system's dialog, which opens at the nearest folder
 * to a path that is on disk. Returns "" where the user cancelled it, which is no failure.
 */
export async function pickPath(picked: "folder" | "file", title: string, from: string) {
  try {
    const path = await Dialogs.OpenFile({
      Title: title,
      Directory: await Service.FindDialogFolder(from),
      CanChooseDirectories: picked === "folder",
      CanChooseFiles: picked === "file",
      CanCreateDirectories: true,
    });

    return typeof path === "string" ? path : "";
  } catch (error) {
    if (String(error).includes("cancelled by user")) {
      return "";
    }
    throw error;
  }
}

// One question dialog for the whole frontend: Nuxt UI keeps every overlay made for good.
const confirmDialog = useOverlay().create(ConfirmDialog);

/**
 * Asks the user a question in PMT's own dialog. Returns true to go ahead, false for the other way
 * on, and undefined where the user cancelled or closed the dialog.
 */
export async function askConfirm(
  props: Parameters<typeof confirmDialog.open>[0],
): Promise<boolean | undefined> {
  return confirmDialog.open(props);
}
