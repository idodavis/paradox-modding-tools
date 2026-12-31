import { plural } from "./format";

/**
 * Holds the longest sides, in CSS pixels, the pages draw a picture at: an icon in a row or a card,
 * a picture in a canvas node, a detail box or a gallery, and a painting behind a band.
 */
export const PICTURE_SIDES = { icon: 64, picture: 256, painting: 1024 };

/** Returns the name of the file or folder at a path. */
export function nameOf(path: string): string {
  return path.split(/[\\/]/).at(-1) ?? "";
}

/** Names files and folders in a few words: one by its name, several by their count, as "2 folders". */
export function describeItems(items: { name: string; isDir: boolean }[]): string {
  const [first] = items;
  if (items.length === 1) return first?.name ?? "";
  const isAlike = items.every(({ isDir }) => isDir === first?.isDir);

  return plural(items.length, isAlike ? (first?.isDir ? "folder" : "file") : "item");
}

/** Tells whether a folded path is the given one, or in the folder at it. */
export function isWithin(root: string, foldedPath: string): boolean {
  return foldedPath === root || foldedPath.startsWith(`${root}/`);
}

/**
 * Returns the address a page reads a file at: whole, or a picture no longer than the given side in
 * CSS pixels.
 */
export function fileUrl(path: string, side?: number): string {
  const url = `/files?path=${encodeURIComponent(path)}`;

  // A side is rounded up to a power of two, so a picture drawn at two sizes is mostly read once.
  return side ? `${url}&size=${2 ** Math.ceil(Math.log2(side * window.devicePixelRatio))}` : url;
}
