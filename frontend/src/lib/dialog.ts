import { Dialogs } from "@wailsio/runtime";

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
