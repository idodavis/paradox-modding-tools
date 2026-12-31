import { languages } from "monaco-editor/editor/editor.api";

import type { Place } from "@services/workspace/models";

const PLAIN = "plaintext";

/**
 * Returns the id of a file's editor language: the one Go names for a file of the game, else the one
 * Monaco knows by the file's name.
 */
export function findLanguage(place: Pick<Place, "name" | "language"> | null | undefined): string {
  if (!place) return PLAIN;
  if (place.language) return place.language;
  const name = place.name.toLowerCase();
  const isNamed = (known: string) => known.toLowerCase() === name;
  const isEnding = (ending: string) => name.endsWith(ending.toLowerCase());
  const listed = languages.getLanguages();
  const found =
    listed.find(({ filenames }) => filenames?.some(isNamed)) ??
    listed.find(({ extensions }) => extensions?.some(isEnding));

  return found?.id ?? PLAIN;
}

/** Returns the name Monaco knows an editor language by, such as Paradox Script or Markdown. */
export function describeLanguage(id: string): string {
  const language = languages.getLanguages().find((listed) => listed.id === id);

  return language?.aliases?.[0] ?? "Plain text";
}
