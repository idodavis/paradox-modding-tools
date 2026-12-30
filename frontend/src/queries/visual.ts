import { defineQueryOptions } from "@pinia/colada";

import type { Coat } from "@services/visual/models";
import * as visual from "@services/visual/service";

/** Names a coat of a file, with the variant picked in each of its lists. */
interface PickedCoat {
  path: string;
  key: string;
  picks: Partial<Record<string, string>>;
}

export const VISUAL_QUERY_KEYS = {
  root: ["visual"] as const,
  /** Covers the list of a file's coats, and each of them drawn. */
  coats: (path: string) => [...VISUAL_QUERY_KEYS.root, "coats", path] as const,
  coatList: (path: string) => [...VISUAL_QUERY_KEYS.coats(path), "list"] as const,
  coat: ({ path, key, picks }: PickedCoat) =>
    [...VISUAL_QUERY_KEYS.coats(path), "coat", key, picks] as const,
  colors: () => [...VISUAL_QUERY_KEYS.root, "colors"] as const,
  textures: (role: string) => [...VISUAL_QUERY_KEYS.root, "textures", role] as const,
  frames: () => [...VISUAL_QUERY_KEYS.root, "frames"] as const,
  ddsPictures: (path: string) => [...VISUAL_QUERY_KEYS.root, "dds-pictures", path] as const,
};

export const coatsQuery = defineQueryOptions((path: string) => ({
  key: VISUAL_QUERY_KEYS.coatList(path),
  query: async () => (await visual.ListCoats(path)) ?? [],
}));

export const coatQuery = defineQueryOptions((picked: PickedCoat) => ({
  key: VISUAL_QUERY_KEYS.coat(picked),
  query: () => visual.ResolveCoat(picked.path, picked.key, picked.picks),
  // A new pick shows the last answer until its own arrives, so the view never blanks.
  placeholderData: (previous: Coat | undefined) => previous,
}));

export const colorsQuery = defineQueryOptions({
  key: VISUAL_QUERY_KEYS.colors(),
  query: async () => (await visual.ListColors()) ?? [],
});

export const texturesQuery = defineQueryOptions((role: string) => ({
  key: VISUAL_QUERY_KEYS.textures(role),
  query: async () => (await visual.ListTextures(role)) ?? [],
}));

export const framesQuery = defineQueryOptions({
  key: VISUAL_QUERY_KEYS.frames(),
  query: async () => (await visual.ListFrames()) ?? [],
});

/** Lists the pictures Save as DDS saves for a picture or a folder. */
export const ddsPicturesQuery = defineQueryOptions((path: string) => ({
  key: VISUAL_QUERY_KEYS.ddsPictures(path),
  query: () => visual.FindPictureFiles(path),
}));
