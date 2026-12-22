import { joinPath } from "@/lib/path";
import type { Site } from "@internal/document";
import { Encoding } from "@internal/files";
import type { Range } from "@internal/jomini";
import { EditWork } from "@internal/loadorder";
import type { EditPart, FileEdit } from "@internal/loadorder";
import type { Mod, Place } from "@services/workspace";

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

/** Returns whether a site begins on a line of a range of its own file. */
export function startsInRange(site: Site | undefined, range: Range) {
  const line = site?.range.startLineNumber ?? 0;

  return line >= range.startLineNumber && line <= range.endLineNumber;
}

/** Returns whether a site begins on a line of another site of its file. */
export function startsWithin(site: Site | undefined, outer: Site) {
  return site?.path === outer.path && startsInRange(site, outer.range);
}
