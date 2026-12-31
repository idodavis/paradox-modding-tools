import type { Game } from "@internal/engine/game/models";
import type { AddedMod, Mod, NewMod } from "@services/workspace/models";

/** Holds what the user fills in of a mod to make. */
export interface ModFields {
  name: string;
  /** The folder it is made in, or "" for the game's mod folder. */
  dir: string;
  description: string;
  thumbnail: string;
  /** The game's folders to make in it. */
  folders: string[];
  /** The ids of the rows of the mods it needs. */
  dependencies: string[];
}

/** A mod to add, as a list shows it: one on the disk, or the fields of one to make. */
export interface ModRow {
  id: string;
  name: string;
  mod?: Mod;
  fields?: ModFields;
}

export function makeFields(game: Game | null | undefined): ModFields {
  const folders = (game?.modFolders ?? []).map(({ folder }) => folder);

  return { name: "", dir: "", description: "", thumbnail: "", folders, dependencies: [] };
}

/** Returns what Go makes a mod from: its fields, the language of its text, and the rows of the mods it may need. */
export function toNewMod(fields: ModFields, language: string, rows: ModRow[]): NewMod {
  const dependencies = rows
    .filter(({ id }) => fields.dependencies.includes(id))
    .map(({ mod, name }) => ({ id: mod?.descriptor.id || name.trim(), title: name.trim() }));

  return { ...fields, name: fields.name.trim(), language, dependencies };
}

/** Returns what Go adds a mod from: the one of a row, or a new one, which it makes. */
export function toAddedMod(mod: Mod | undefined, newMod: NewMod | null = null): AddedMod {
  return {
    id: "",
    dir: mod?.dir ?? "",
    color: mod?.color ?? "",
    calendar: mod?.calendar ?? { eras: null, months: null },
    workshopId: mod?.workshopId ?? "",
    disabled: mod?.disabled ?? false,
    external: mod?.external ?? false,
    base: mod?.base ?? "",
    new: newMod,
    before: "",
  };
}
