/** The workspace store holds the active workspace's id and what every page reads of the open workspace. */
import { defineStore } from "pinia";
import { useMutation, useQuery } from "@pinia/colada";
import { useLocalStorage } from "@vueuse/core";
import { Events } from "@wailsio/runtime";
import { shallowRef } from "vue";
import { useRouter } from "vue-router";

import { homeRoute } from "@/app/pages";
import { confirm } from "@/lib/feedback";
import { nameOf } from "@/lib/file";
import { list } from "@/lib/format";
import { loadQuery } from "@/lib/query";
import { deleteStored, workspaceKey } from "@/lib/storage";
import { saveUnsaved } from "@/pages/code/editor/models";
import { placeQuery, stateQuery, workspacesQuery } from "@/queries/workspace";
import { Hiding } from "@internal/engine/game/models";
import type { Mod as ModRecord, PlainFolder, Workspace } from "@services/app/models";
import * as app from "@services/app/service";
import type { AddedMod, Mod, Place } from "@services/workspace/models";
import * as workspace from "@services/workspace/service";

import { useSettingsStore } from "./settings";
import { useUndoStore } from "./undo";
import { useWindowsStore } from "./windows";

/** VANILLA is Go's name for the game's own files as an origin. */
export const VANILLA = "vanilla";
/** ORIGIN_AGENT_FOLDER is Go's name, as an origin, for the files of the agent folder that are in no mod. */
export const ORIGIN_AGENT_FOLDER = "agentFolder";

/** isUnmounted reports whether a file sits in the agent folder at a path the game would load in a mod. */
export function isUnmounted(place: Pick<Place, "origin" | "hiding" | "isDir">): boolean {
  return (
    place.origin === ORIGIN_AGENT_FOLDER && place.hiding === Hiding.HidingUnmounted && !place.isDir
  );
}

/** The kind of drag data that holds the paths of the rows dragged from the explorer, as JSON. */
export const FILE_DRAG = "application/x-pmt-file";

/** Returns the files and folders that a drag from the explorer carries, or none for another drag. */
export function loadDragged(event: DragEvent): Promise<Place[]> {
  return loadPlaces(JSON.parse(event.dataTransfer?.getData(FILE_DRAG) || "[]") as string[]);
}

export async function loadPlaces(paths: string[]): Promise<Place[]> {
  const places = await Promise.all(paths.map((path) => loadQuery(placeQuery(path))));

  return places.flatMap((place) => place ?? []);
}

export const useWorkspaceStore = defineStore("workspace", () => {
  const id = useLocalStorage("pmt.workspace.activeId", "");
  const toast = useToast();
  const router = useRouter();
  const { data: state } = useQuery(stateQuery);
  const { data: workspaces } = useQuery(workspacesQuery);
  const { mutate: openWorkspace } = useMutation({
    mutation: async (workspaceId: string) => {
      // Each app window finds its tabs in the layout once the workspace is open.
      await app.OpenLayout(workspaceId);
      if (workspaceId && id.value === workspaceId) await workspace.Open(workspaceId);
    },
  });
  const { mutate: update } = useMutation({
    mutation: (record: Workspace) => workspace.UpdateWorkspace(record),
  });
  const { mutate: deleteWorkspace } = useMutation({
    mutation: ({ record, withFolders }: { record: Workspace; withFolders: boolean }) =>
      workspace.DeleteWorkspace(record.id, withFolders),
    onSuccess: (kept, { record }) => {
      toast.add({
        title: `${record.name} removed`,
        description: kept,
        color: kept ? "warning" : "success",
      });
      deleteStored(workspaceKey(record.id));
      if (id.value === record.id) open("");
    },
  });
  const { mutate: moveToMod } = useMutation({
    mutation: async ({ path, modId }: { path: string; modId: string }) => {
      const to = await workspace.ResolveCopy(path, modId);
      await useUndoStore().move(`Moved to ${originName(modId)}`, [{ from: path, to }]);
    },
  });

  /** What the drag under way carries, in any app window. The browser tells it only at the drop. */
  const dragged = useLocalStorage<Place[]>("pmt.code.dragged", []);

  /** Puts files and folders in a drag, to be moved, copied or opened where they are dropped. */
  function carry(event: DragEvent, places: Place[]): void {
    if (!event.dataTransfer) return;
    dragged.value = places;
    event.dataTransfer.effectAllowed = "copyMove";
    event.dataTransfer.setData(FILE_DRAG, JSON.stringify(places.map(({ path }) => path)));
  }

  const failure = shallowRef<{ id: string; reason: string } | null>(null);
  Events.On("workspace:failed", ({ data }) => (failure.value = { id: id.value, reason: data }));
  Events.On("workspace:opened", () => (failure.value = null));

  /** activeId returns the active workspace's id, or "" if there is none. */
  const activeId = (): string => id.value;

  /** isOpen reports whether the active workspace is open in Go. */
  const isOpen = (): boolean => !!id.value && !!state.value?.open && state.value.id === id.value;

  /** active returns the active workspace as Go lists it, or undefined. */
  const active = () => workspaces.value?.find((row) => row.record.id === id.value);

  /** findMod returns a mod of the active workspace, or undefined for an unknown mod. */
  const findMod = (modId: string) => active()?.mods?.find((mod) => mod.id === modId);

  /** Finds a folder that the user added to the active workspace beside its mods, by its origin. */
  function findAdded(origin: string): PlainFolder | undefined {
    return active()?.record.folders?.find((folder) => folder.id === origin);
  }

  /** Tells whether an origin is a folder that is no mod: the agent folder or one the user added. */
  function isPlainFolder(origin: string): boolean {
    return origin === ORIGIN_AGENT_FOLDER || !!findAdded(origin);
  }

  /**
   * originName returns the name of the active workspace's game, of one of its
   * mods or of its folders, or the origin if unknown.
   */
  const originName = (origin: string): string => {
    if (origin === ORIGIN_AGENT_FOLDER) return "Agent Notes";
    const added = findAdded(origin);
    if (added) return nameOf(added.folder);
    const mod = findMod(origin);
    if (mod) return nameMod(mod);
    if (origin !== VANILLA) return origin;

    return active()?.game?.name ?? origin;
  };

  /** Returns a mod's name, or that of its folder: one whose folder is gone has no descriptor. */
  const nameMod = ({ descriptor, dir }: Mod): string => descriptor.name || nameOf(dir);

  /** describeFolder returns a file's folder as a list shows it, after its origin's name. */
  const describeFolder = (place: Place): string =>
    [originName(place.origin), place.folder].filter(Boolean).join(" › ");

  /** originColor returns an origin's color as CSS. The given color is the mod's own, for another workspace. */
  const originColor = (origin: string, recorded?: string): string => {
    const record = active()?.record;
    const color =
      recorded ??
      (origin === VANILLA
        ? record?.gameColor
        : origin === ORIGIN_AGENT_FOLDER
          ? record?.agentFolderColor
          : (findMod(origin) ?? findAdded(origin))?.color);
    if (!color) return origin === ORIGIN_AGENT_FOLDER ? "var(--fg-2)" : "var(--game)";

    return isCustom(color) ? color : `var(--${color})`;
  };

  /** Tells whether pictures, dots and the explorer show the origins' colors. */
  const isColored = (): boolean => useSettingsStore().isOn("appearance.modColors");

  /** Returns an origin's color for a picture's border or a dot, or a neutral one where they show none. */
  const markColor = (origin: string, recorded?: string): string =>
    isColored() ? originColor(origin, recorded) : "var(--line-2)";

  /** Returns the color of an origin's name in text, lifted toward the text so a dark one reads. */
  const originTextColor = (origin: string): string => {
    if (isDisabled(origin)) return "var(--fg-3)";

    return useSettingsStore().isOn("appearance.modNameColors")
      ? `color-mix(in oklab, ${originColor(origin)} 70%, var(--fg-1))`
      : "var(--fg-1)";
  };

  /** Tells whether a mod of the active workspace is disabled: neither PMT nor the game loads it. */
  const isDisabled = (modId: string): boolean => !!findMod(modId)?.disabled;

  /** isExternal reports whether a mod of the active workspace is an external mod. */
  const isExternal = (modId: string): boolean => !!findMod(modId)?.external;

  /** isCustom reports whether a mod's color is a CSS color rather than one of the theme's slots. */
  const isCustom = (color: string | undefined): boolean => !!color && CSS.supports("color", color);

  /** listSwatches returns the swatches of an origin's color, one for each slot of the theme. */
  const listSwatches = () =>
    (state.value?.colorSlots ?? []).map((slot) => ({
      value: slot,
      background: `var(--${slot})`,
      label: `Color ${slot}`,
    }));

  /** listMods returns the active workspace's mods in load order. */
  const listMods = (): Mod[] => active()?.mods ?? [];

  /**
   * listOwnMods returns the user's own mods, the ones PMT writes into and
   * publishes: all but external mods and broken mods.
   */
  const listOwnMods = (): Mod[] => listMods().filter((mod) => !mod.external && !mod.broken);

  /** listModIds returns the ids of the active workspace's mods in load order. */
  const listModIds = (): string[] => listMods().map((mod) => mod.id);

  /** open makes a workspace active and asks Go to open it, or leaves the active one for "". */
  function open(workspaceId: string): void {
    id.value = workspaceId;
    openWorkspace(workspaceId);
  }

  /**
   * Makes a workspace with its mods and opens it on its first page. Returns false, with nothing
   * made, if the user cancels to keep the unsaved text of the open workspace.
   */
  async function create(
    { name, install, language }: Pick<Workspace, "name" | "install" | "language">,
    mods: AddedMod[],
  ): Promise<boolean> {
    if (!(await saveUnsaved(`Opening ${name}`))) return false;
    const record = await workspace.CreateWorkspace(name, install, language, mods);
    open(record.id);
    // Another app window may show that page.
    void router
      .replace(homeRoute(record))
      .then((failure) => failure && useWindowsStore().showFreePage());

    return true;
  }

  /** updateMod writes some fields of a mod's record. It rejects if the mod has no record. */
  async function updateMod(
    workspaceId: string,
    modId: string,
    changes: Partial<ModRecord>,
  ): Promise<void> {
    const row = workspaces.value?.find((listed) => listed.record.id === workspaceId);
    const record = row?.record.mods?.find((mod) => mod.id === modId);
    if (!record) throw new Error("The mod's record was not found, so the change was not saved.");
    await workspace.UpdateMod(workspaceId, { ...record, ...changes });
  }

  /** listMoves returns menu items that move an agent folder's file to its path in one of the user's own mods. */
  const listMoves = (path: string) =>
    listOwnMods().map((mod) => ({
      label: mod.descriptor.name,
      onSelect: () => moveToMod({ path, modId: mod.id }),
    }));

  /** remove asks, then removes a workspace, and its own files if the user says so. It returns whether it went. */
  async function remove(record: Workspace): Promise<boolean> {
    const { agents, collection } = await workspace.FindOwnFolders(record.id);
    const owned = [
      agents && `its agents' instructions, skills and plans in ${agents}`,
      collection && `the text and pictures of its collection in ${collection}`,
    ].filter(Boolean);
    const files = owned.length
      ? ` It also has ${list(owned)}. Keep them, or move them to PMT's trash, which is emptied when PMT next starts.`
      : "";
    const choice = await confirm.open({
      title: `Remove ${record.name}?`,
      body: `The workspace leaves PMT. Its mod folders stay on disk, and you can add them to another workspace.${files}`,
      confirm: files ? "Remove, keep the files" : "Remove workspace",
      alternative: files && "Remove and delete the files",
      destructive: true,
    });
    if (!choice) return false;
    if (record.id === id.value && !(await saveUnsaved(`Removing ${record.name}`))) return false;
    deleteWorkspace({ record, withFolders: choice === "alternative" });

    return true;
  }

  return {
    dragged,
    carry,
    failure,
    activeId,
    isOpen,
    active,
    update,
    isPlainFolder,
    originName,
    describeFolder,
    originColor,
    isColored,
    markColor,
    originTextColor,
    nameMod,
    isDisabled,
    isExternal,
    isCustom,
    listSwatches,
    listMods,
    listOwnMods,
    listModIds,
    open,
    create,
    updateMod,
    listMoves,
    remove,
  };
});
