import { defineStore } from "pinia";
import { useMutation, useQuery } from "@pinia/colada";
import { useEventBus, type EventBusKey } from "@vueuse/core";
import { Events } from "@wailsio/runtime";
import type { IPosition, IRange } from "monaco-editor";
import { nextTick, watch } from "vue";
import { useRouter } from "vue-router";

import { listShownTools } from "@/app/pages";
import { findAppWindow, IS_MAIN_WINDOW, MAIN_WINDOW, THIS_ROW, THIS_WINDOW } from "@/app/windows";
import { isWithin } from "@/lib/file";
import { flushTexts, saveUnsaved } from "@/pages/code/editor/models";
import { layoutQuery } from "@/queries/app";
import { placeQuery } from "@/queries/workspace";
import type { LayoutPart, WindowRequest } from "@services/app/models";
import * as app from "@services/app/service";
import type { Place } from "@services/workspace/models";

import { useEditorStore, type Source } from "./editor";
import { useUploadStore } from "./uploads";
import { useWorkspaceStore, VANILLA } from "./workspace";

/** A wiki page by its title, or a lexicon row by its database and key. */
export type WikiLookup = { title: string } | { database: string; key: string };

/** What one app window asks of another. */
type Asked =
  | { type: "tab-requested"; tab: string; from: string }
  | { type: "tabs-handed"; part: LayoutPart; skipsMissing?: boolean }
  | { type: "show"; place: Place; selection?: IPosition | IRange; source?: Source }
  | { type: "discarded"; place: Place }
  | { type: "page"; path: string }
  | { type: "prompt"; text: string }
  | { type: "wiki"; lookup: WikiLookup }
  | { type: "command"; command: string; payload?: unknown };

/** The key of the bus a command travels on. */
export const COMMAND_BUS: EventBusKey<string> = Symbol("pmt.command");

/** Which app window has what, and what passes between them. */
export const useWindowsStore = defineStore("windows", () => {
  const workspace = useWorkspaceStore();
  const router = useRouter();
  const { data: layout } = useQuery(layoutQuery);
  const { data: codeFile } = useQuery(() => ({
    ...placeQuery(findActivePath("code")),
    enabled: !!findActivePath("code") && workspace.isOpen(),
  }));
  const commandBus = useEventBus(COMMAND_BUS);
  const wikiBus = useEventBus<WikiLookup>("pmt.wiki");

  const { mutate: showWindow } = useMutation({
    mutation: (name: string) => app.ShowWindow(name),
  });
  const { mutate: closeOther } = useMutation({
    mutation: (name: string) => app.CloseWindow(name),
  });
  const { mutate: askOther } = useMutation({
    mutation: async ({ toFront, ...request }: WindowRequest & { toFront: boolean }) => {
      await app.AskWindow(request);
      if (toFront) await app.ShowWindow(request.to);
    },
  });
  const { mutate: give } = useMutation({ mutation: giveTabs });
  const { mutate: closeWindow } = useMutation({
    mutation: async () => {
      if (IS_MAIN_WINDOW) {
        if (!(await saveUnsaved("Closing PMT"))) return;
        if (!(await useUploadStore().confirmStop("Closing PMT", "Stop it and close"))) return;
      } else {
        const editor = useEditorStore();
        await letGo(THIS_WINDOW);
        const ids = editor.listTabs().map((tab) => tab.id);
        if (THIS_ROW?.part) await giveTabs({ ids, to: findHolder("code") });
        await editor.handIn();
      }

      await app.CloseWindow(THIS_WINDOW);
    },
  });
  const { mutate: open } = useMutation({
    mutation: async ({ name, url, ids }: { name: string; url: string; ids: string[] }) => {
      await letGo(name);
      if (ids.length) await sendOut(ids, (part) => app.OpenWindow(name, url, part));
      else await app.OpenWindow(name, url, null);
    },
  });

  Events.On("app:window-asked", ({ data }) => {
    if (data.to === THIS_WINDOW) answer(data.asked as Asked);
  });
  Events.On("app:window-closing", ({ data }) => {
    if (data === THIS_WINDOW) closeWindow();
  });
  // Another app window may have switched the workspace, which this one's address then names too.
  Events.On("workspace:opened", ({ data: id }) => {
    const { name, params } = router.currentRoute.value;
    if (id === workspace.activeId() && "id" in params && params.id !== id)
      void router.replace({ name, params: { id } });
  });
  if (IS_MAIN_WINDOW) {
    watch(
      () => isPoppedOut(String(router.currentRoute.value.name)),
      (isGone) => isGone && showFreePage(),
    );
  }

  /** Shows the first page that no other app window shows, or the Library where there is none. */
  function showFreePage(): void {
    const page = listShownTools().find((name) => !isPoppedOut(name));
    const params = { id: workspace.activeId() };
    void router.push(page ? { name: page, params } : { name: "library" });
  }

  /**
   * Asks something of an app window, which comes to the front unless told not to. This one does it
   * at once.
   */
  function ask(to: string, asked: Asked, toFront = true): void {
    if (to === THIS_WINDOW) answer(asked);
    else askOther({ to, asked, toFront });
  }

  function answer(asked: Asked): void {
    const editor = useEditorStore();
    if (asked.type === "tab-requested") give({ ids: [asked.tab], to: asked.from });
    else if (asked.type === "tabs-handed") void editor.takeIn(asked.part, asked.skipsMissing);
    else if (asked.type === "show") editor.showHere(asked.place, asked.selection, asked.source);
    else if (asked.type === "discarded") void editor.dropUnsaved(asked.place);
    else if (asked.type === "page") void router.push(asked.path);
    else if (asked.type === "prompt") commandBus.emit("agent.ask", asked.text);
    else if (asked.type === "wiki") void showLookup(asked.lookup);
    else void runCommand(asked.command, asked.payload);
  }

  /** Lists the names of the open app windows, in the order of their names. */
  function listWindows(): string[] {
    return Object.keys(layout.value?.appWindows ?? {});
  }

  function isPoppedOut(name: string): boolean {
    return listWindows().includes(name);
  }

  /**
   * Returns the app window that has a row of APP_WINDOWS, by its name: its own while it is popped
   * out. Else a part of Code is with Code, and anything else in the main one.
   */
  function findHolder(name: string): string {
    if (isPoppedOut(name)) return name;

    return findAppWindow(name)?.part ? findHolder("code") : MAIN_WINDOW;
  }

  /** Tells whether this app window has a row. None does until Go has said what is open. */
  function holds(name: string): boolean {
    return !!layout.value && findHolder(name) === THIS_WINDOW;
  }

  /** Names the part of the layout whose tabs this app window shows, or "" for none. */
  function ownPart(): string {
    const name = IS_MAIN_WINDOW ? "code" : THIS_WINDOW;

    return findAppWindow(name)?.hasEditors && holds(name) ? name : "";
  }

  /** Returns the app window that has the file with the given key open, or "" when none does. */
  function holderOf(key: string): string {
    const isHere = useEditorStore()
      .listTabs()
      .some((tab) => tab.key === key);
    if (isHere) return THIS_WINDOW;
    const [name] =
      Object.entries(layout.value?.parts ?? {}).find(
        ([part, held]) => part !== ownPart() && held?.paths?.[key] !== undefined,
      ) ?? [];

    return name ? findHolder(name) : "";
  }

  /**
   * Returns the app window that shows a file: the one that has it open, else the one popped out to
   * explore its folder, else this one if it is of editors alone, else the one that has Code.
   */
  function findFileHolder(place: Place): string {
    const holder = holderOf(place.foldedPath);
    if (holder) return holder;
    let [explorer] =
      Object.entries(layout.value?.appWindows ?? {}).find(
        ([, folder]) => folder && isWithin(folder, place.foldedPath),
      ) ?? [];
    if (place.origin === VANILLA) explorer = "game";
    else if (workspace.isExternal(place.origin)) explorer = "external";
    if (explorer && isPoppedOut(explorer)) return explorer;

    return THIS_ROW?.part === "editor" ? THIS_WINDOW : findHolder("code");
  }

  /** Returns the path of the file that a part of the layout shows, or "". */
  function findActivePath(name: string): string {
    return layout.value?.parts?.[name]?.file ?? "";
  }

  /** Returns what an app window shows, as Health or the name of a folder or a file. */
  function describeWindow(name: string): string {
    const row = findAppWindow(name);
    const [, folder = ""] = name.split(/:(.*)/s);
    const path = row?.part === "editor" ? findActivePath(name) : folder;

    return path.split(/[\\/]/).at(-1) || (row?.title ?? "Main window");
  }

  /** Gives Go what this app window alone has, before another one shows the given row. */
  async function letGo(name: string): Promise<void> {
    await flushTexts();
    if (name !== "code" && name !== "terminal") return;
    // Imported here because the terminal store needs the command table, which needs this store.
    await (await import("./terminal")).useTerminalStore().handOver();
  }

  /** Hands tabs by their ids to another app window, which finds the unsaved text in Go. */
  async function giveTabs({ ids, to }: { ids: string[]; to: string }): Promise<void> {
    const send = (part: LayoutPart) =>
      app.AskWindow({ to, asked: { type: "tabs-handed", part } satisfies Asked });
    await flushTexts();
    if (useEditorStore().loaded) return sendOut(ids, send);
    // While the workspace opens, Go alone has the tabs, and drops those of a group or a folder.
    const kept = THIS_WINDOW.includes(":") && layout.value?.parts?.[THIS_WINDOW];
    if (kept) await send(kept);
  }

  /** Takes tabs out for another app window, and in again where that one cannot have them. */
  async function sendOut(ids: string[], send: (part: LayoutPart) => Promise<void>): Promise<void> {
    const editor = useEditorStore();
    const part = editor.takeOut(ids);
    await send(part).catch(async (error: unknown) => {
      await editor.takeIn(part);
      throw error;
    });
  }

  /** Shows a lookup in Code's Wiki pane. */
  async function showLookup(lookup: WikiLookup): Promise<void> {
    await showCode();
    useEditorStore().wiki = true;
    await nextTick();
    wikiBus.emit(lookup);
  }

  async function runCommand(command: string, payload?: unknown): Promise<void> {
    await showCode();
    commandBus.emit(command, payload);
  }

  /**
   * Opens a row of APP_WINDOWS in an app window of its own with the given tabs, or brings it to the
   * front if it is open. Of a row that has several, its key alone opens one more.
   */
  function popOut(name: string, ids: string[] = [], query: Record<string, string> = {}): void {
    if (isPoppedOut(name)) {
      showWindow(name);

      return;
    }

    const isOneMore = !!findAppWindow(name)?.hasSeveral && !name.includes(":");
    const target = isOneMore ? `${name}:${findNumber(name)}` : name;

    // A page shown here takes its query along.
    const current = router.currentRoute.value;
    const route = router.resolve({
      name: findAppWindow(name)?.page ?? "code",
      params: { id: workspace.activeId() },
      query: current.name === name ? current.query : undefined,
    });
    const url = `/?${new URLSearchParams({ window: target, ...query })}${route.href}`;
    open({ name: target, url, ids });
  }

  /** Returns the lowest number that no open app window of a row has. */
  function findNumber(row: string): number {
    let number = 1;
    while (isPoppedOut(`${row}:${number}`)) number++;

    return number;
  }

  /** Closes this app window, whose tabs go back to Code. The main one stays. */
  function dockBack(): void {
    if (!IS_MAIN_WINDOW) closeOther(THIS_WINDOW);
  }

  /** Shows a lookup in the Wiki pane, wherever that is. */
  function lookUp(lookup: WikiLookup): void {
    ask(findHolder("wiki"), { type: "wiki", lookup });
  }

  /** Has an app window on Code's route carry out a command, the one that has Code by default. */
  function sendCommand(command: string, name = findHolder("code"), payload?: unknown): void {
    ask(name, { type: "command", command, payload });
  }

  /** Shows Code for the active workspace in this app window and waits for it to draw. */
  async function showCode(): Promise<void> {
    await router.push({ name: "code", params: { id: workspace.activeId() } });
    await nextTick();
  }

  return {
    layout,
    codeFile,
    listWindows,
    isPoppedOut,
    findHolder,
    holds,
    ownPart,
    holderOf,
    findFileHolder,
    describeWindow,
    showFreePage,
    popOut,
    dockBack,
    ask,
    showWindow,
    closeOther,
    lookUp,
    sendCommand,
    showCode,
  };
});
