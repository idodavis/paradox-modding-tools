import { joinPath } from "@/lib/path";
import { Encoding, Format } from "@internal/files";
import { EditWork } from "@internal/loadorder";
import type { EditPart, FileEdit } from "@internal/loadorder";
import type { Mod, Place } from "@services/workspace";

/** The icon name of each format that has its own. */
const FORMAT_ICON_NAMES: Partial<Record<Format, string>> = {
  [Format.FormatScript]: "i-lucide-file-code",
  [Format.FormatGUI]: "i-lucide-layout-template",
  [Format.FormatLocalization]: "i-lucide-languages",
  [Format.FormatImage]: "i-lucide-image",
  [Format.FormatWebImage]: "i-lucide-image",
  [Format.FormatTable]: "i-lucide-table",
  [Format.FormatDescriptor]: "i-lucide-file-cog",
  [Format.FormatReadme]: "i-lucide-file-text",
  [Format.FormatMarkdown]: "i-lucide-file-text",
  [Format.FormatText]: "i-lucide-file-text",
  [Format.FormatFont]: "i-lucide-type",
};

/** The encodings a text file is saved in, by the words for each. */
export const ENCODING_LABELS: Record<string, string> = {
  [Encoding.EncodingUTF8]: "UTF-8",
  [Encoding.EncodingUTF8BOM]: "UTF-8 BOM",
  [Encoding.EncodingWindows1252]: "Windows-1252",
};

/** Returns the part of a file edit that works on a file or a folder and writes no text. */
export function makeEditPart(work: EditWork, path: string, newPath = ""): EditPart {
  return { work, path, newPath, edits: { hash: "", edits: null }, text: null };
}

/** Returns the file edit that moves or copies files to the same relative path in a mod. */
export function makeSendEdit(work: EditWork, sent: Place[], mod: Mod): FileEdit {
  return {
    label: `${work === EditWork.WorkCopy ? "Copy" : "Move"} to ${mod.name}`,
    parts: sent.map((place) =>
      makeEditPart(work, place.path, joinPath(mod.folder, place.relativePath)),
    ),
  };
}

/** Returns the icon name of a file by its format, and a plain file's for any other. */
export function findIconName(format: Format | undefined) {
  return (format && FORMAT_ICON_NAMES[format]) ?? "i-lucide-file";
}
