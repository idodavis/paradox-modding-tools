/**
 * The terminal store: the shells of this window. The terminal's own window holds them while it is open, else the one
 * that has Code does, with one xterm per shell.
 */
import { defineStore } from "pinia";
import { useMutation, useQuery } from "@pinia/colada";
import { FitAddon } from "@xterm/addon-fit";
import { SerializeAddon } from "@xterm/addon-serialize";
import { Unicode11Addon } from "@xterm/addon-unicode11";
import { WebLinksAddon } from "@xterm/addon-web-links";
import { Terminal, type IBufferCellPosition, type ILink, type ITheme } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { useLocalStorage } from "@vueuse/core";
import { Browser, Clipboard, Stream } from "@wailsio/runtime";
import { upperFirst } from "es-toolkit";
import { computed, markRaw, shallowReactive, shallowRef, watch } from "vue";

import { findByShortcut, listPressedKeys } from "@/app/commands";
import { shellsQuery } from "@/queries/terminal";
import type { Screen, Shell } from "@services/terminal/models";
import * as terminal from "@services/terminal/service";
import type { Place } from "@services/workspace/models";

import { useEditorStore } from "./editor";
import { useSettingsStore } from "./settings";
import { useWindowsStore } from "./windows";

/** A Console is one shell as this window draws it: its xterm and its stream from Go. */
interface Console {
  shell: Shell;
  xterm: Terminal;
  fit: FitAddon;
  serialize: SerializeAddon;
  stream: ReturnType<typeof Stream>;
  offset: number; // the output xterm has drawn up to
}

/** A Message is what this window sends Go on a shell's stream. */
interface Message {
  shell?: string;
  input?: string;
  binary?: string;
  columns?: number;
  rows?: number;
  offset?: number;
}

/** ANSI holds the eight ANSI colors, as xterm's theme names them. */
const ANSI = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"] as const;
/** APP_COMMANDS holds the commands whose shortcuts still reach the app from a terminal. */
const APP_COMMANDS = [
  "palette.open",
  "editor.goToFile",
  "editor.togglePanel",
  "terminal.toggle",
  "editor.lastTab",
];
const decoder = new TextDecoder();

export const useTerminalStore = defineStore("terminal", () => {
  const editor = useEditorStore();
  const settings = useSettingsStore();
  const windows = useWindowsStore();
  const consoles = shallowReactive(new Map<string, Console>());
  // Shared by all windows, so the next window to hold the shells shows the same one.
  const active = useLocalStorage("pmt.terminal.active", "");
  const findOpen = shallowRef(false);
  const away = shallowRef(false);
  // Whether the next shell drawn takes the keyboard.
  let isFocusing = false;
  const holding = computed(() => !away.value && windows.holds("terminal"));
  const { data: shells } = useQuery(() => ({ ...shellsQuery, enabled: holding.value }));

  const { mutate: start } = useMutation({
    mutation: ({ program, folder }: { program: string; folder?: string }) =>
      launch((path, columns, rows) => terminal.Start(path, program, columns, rows), folder),
  });
  const { mutateAsync: run } = useMutation({
    mutation: (command: string[]) =>
      launch((path, columns, rows) => terminal.Run(path, command, columns, rows)),
  });
  const { mutate: close } = useMutation({ mutation: (id: string) => terminal.Close(id) });
  const { mutate: sendFile } = useMutation({
    mutation: async () => {
      const place = findFile();
      const shellConsole = consoles.get(active.value);
      if (!place || !shellConsole) return;
      shellConsole.xterm.paste(await terminal.ResolveReference(shellConsole.shell.id, place.path));
      shellConsole.xterm.focus();
    },
  });

  watch(
    () => windows.findHolder("terminal"),
    () => (away.value = false),
  );
  watch([holding, shells], syncConsoles, { immediate: true });
  // The theme reaches <html> before this runs.
  watch(
    () =>
      `${JSON.stringify(settings.theme())} ${settings.codeFont().fontFamily} ${settings.value("code.panelTextSize")}`,
    () => consoles.forEach(applyStyle),
    { flush: "post" },
  );

  /** Gives the keyboard to the next shell that is drawn. */
  function focusNext(): void {
    isFocusing = true;
  }

  /** launch starts a shell through the given call and shows it. It starts in the given folder, else the active file's. */
  async function launch(
    begin: (path: string, columns: number, rows: number) => Promise<Shell>,
    folder?: string,
  ): Promise<void> {
    const size = consoles.get(active.value)?.xterm;
    const shell = await begin(folder ?? findFile()?.path ?? "", size?.cols ?? 80, size?.rows ?? 24);
    focusNext();
    active.value = shell.id;
  }

  /** syncConsoles keeps one console for each shell this window holds. */
  function syncConsoles(): void {
    const running = holding.value ? (shells.value ?? []) : [];
    for (const [id, shellConsole] of consoles) {
      if (running.some((shell) => shell.id === id)) continue;
      shellConsole.stream.close();
      shellConsole.xterm.dispose();
      consoles.delete(id);
    }

    for (const shell of running) if (!consoles.has(shell.id)) consoles.set(shell.id, attach(shell));
    // The shell shown stays until the list has loaded and lacks it.
    if (holding.value && shells.value && !consoles.has(active.value))
      active.value = running.at(-1)?.id ?? "";
  }

  /** attach makes a shell's console. Go sends the screen to write first on its stream. */
  function attach(shell: Shell): Console {
    const xterm = new Terminal({
      allowProposedApi: true,
      // A program picks its own colors, as PowerShell does for a folder's name.
      minimumContrastRatio: 4.5,
      windowsPty: shell.build ? { backend: "conpty", buildNumber: shell.build } : undefined,
      linkHandler: { activate: (_event, uri) => openAddress(uri) },
    });
    // xterm's objects are not Vue's to watch.
    const shellConsole: Console = markRaw({
      shell,
      xterm,
      fit: new FitAddon(),
      serialize: new SerializeAddon(),
      stream: Stream("terminal"),
      offset: 0,
    });
    applyStyle(shellConsole);
    const addons = [
      shellConsole.fit,
      shellConsole.serialize,
      new Unicode11Addon(),
      new WebLinksAddon((_, uri) => openAddress(uri)),
    ];
    addons.forEach((addon) => xterm.loadAddon(addon));
    xterm.unicode.activeVersion = "11";
    xterm.registerLinkProvider({
      provideLinks: (row, callback) => void listLinks(shellConsole, row).then(callback),
    });
    xterm.attachCustomKeyEventHandler((event) => applyKey(shellConsole, event));
    const send = (message: Message): void => {
      if (shellConsole.stream.readyState === shellConsole.stream.OPEN) {
        shellConsole.stream.send(JSON.stringify(message));
      }
    };

    xterm.onData((input) => send({ input }));
    xterm.onBinary((binary) => send({ binary }));
    xterm.onResize(({ cols, rows }) => send({ columns: cols, rows }));
    shellConsole.stream.addEventListener("open", () =>
      shellConsole.stream.send(JSON.stringify({ shell: shell.id })),
    );
    let isScreen = true;
    shellConsole.stream.addEventListener("message", (event) => {
      const bytes = new Uint8Array((event as MessageEvent<ArrayBuffer>).data);
      if (isScreen) {
        isScreen = false;
        writeScreen(shellConsole, JSON.parse(decoder.decode(bytes)) as Screen);

        return;
      }

      xterm.write(bytes, () => {
        shellConsole.offset += bytes.length;
        send({ offset: shellConsole.offset });
      });
    });

    return shellConsole;
  }

  /** writeScreen writes the screen Go sent for a shell at the size it was drawn at. */
  function writeScreen(shellConsole: Console, screen: Screen): void {
    shellConsole.offset = screen.offset;
    shellConsole.xterm.resize(screen.columns, screen.rows);
    shellConsole.xterm.write(screen.text, () => fitConsole(shellConsole));
  }

  /**
   * fitConsole fits a console's terminal to its host. It does nothing while the host has no size: a fit then makes the
   * terminal two columns wide, and the shell would wrap its own screen to them for good.
   */
  function fitConsole(shellConsole: Console): void {
    const host = shellConsole.xterm.element?.parentElement;
    if (host && host.clientWidth > 0 && host.clientHeight > 0) shellConsole.fit.fit();
  }

  /** applyStyle sets a console's colors and font from the settings. */
  function applyStyle(shellConsole: Console): void {
    shellConsole.xterm.options.theme = resolveTheme();
    shellConsole.xterm.options.fontFamily = settings.codeFont().fontFamily;
    shellConsole.xterm.options.fontSize = Number(settings.value("code.panelTextSize"));
    fitConsole(shellConsole);
  }

  /** applyKey handles a key pressed in a shell's terminal. It returns true if xterm should handle the key too. */
  function applyKey(shellConsole: Console, event: KeyboardEvent): boolean {
    const isShiftEnter =
      event.key === "Enter" && event.shiftKey && !event.ctrlKey && !event.altKey && !event.metaKey;
    // Shift Enter sends ESC CR, which adds a line in Claude Code. xterm asks again for the keypress, which would send
    // a CR of its own.
    if (isShiftEnter) {
      if (event.type === "keydown") shellConsole.xterm.input("\x1b\r");

      return false;
    }

    if (event.type !== "keydown" || !event.ctrlKey || event.altKey || event.metaKey) return true;
    const key = event.key.toLowerCase();
    if (key === "c" && (event.shiftKey || shellConsole.xterm.hasSelection())) {
      event.preventDefault();
      event.stopPropagation();
      void Clipboard.SetText(shellConsole.xterm.getSelection());

      return false;
    }

    if (key === "f" && !event.shiftKey) {
      event.preventDefault();
      event.stopPropagation();
      findOpen.value = true;

      return false;
    }

    return key !== "v" && !isAppKey(event);
  }

  /** listLinks returns the file links Go finds in the line of the given row, or undefined for a blank line. */
  async function listLinks(shellConsole: Console, row: number): Promise<ILink[] | undefined> {
    const { text, cells } = readLine(shellConsole.xterm, row);
    if (!text.trim()) return undefined;

    return ((await terminal.FindOutputSites(shellConsole.shell.id, text)) ?? []).flatMap(
      (found) => {
        const [start, end] = [cells[found.start], cells[found.end - 1]];
        if (!start || !end) return [];
        const position = {
          lineNumber: found.site.line,
          column: Math.max(found.site.range.startColumn, 1),
        };
        const activate = (): void => editor.show(found.site.place, position, "navigate");

        return [{ range: { start, end }, text: text.slice(found.start, found.end), activate }];
      },
    );
  }

  /** Returns the file the shells work on: this window's active file, else Code's, or null. */
  const findFile = (): Place | null => editor.activeFile() ?? windows.codeFile ?? null;

  /** show draws a shell's terminal in the given element. */
  const show = (id: string, host: HTMLElement): void => {
    const shellConsole = consoles.get(id);
    if (!shellConsole) return;
    // xterm opens once, and after that its element moves.
    host.replaceChildren();
    if (shellConsole.xterm.element) host.append(shellConsole.xterm.element);
    else shellConsole.xterm.open(host);
    fitConsole(shellConsole);
    shellConsole.xterm.refresh(0, shellConsole.xterm.rows - 1);
    if (isFocusing) shellConsole.xterm.focus();
    isFocusing = false;
  };

  /** handOver gives every shell's screen to Go for the next window that holds the shells. Failures are ignored. */
  const handOver = async (): Promise<void> => {
    const screens = [...consoles.values()].map((shellConsole) => ({
      id: shellConsole.shell.id,
      screen: {
        text: shellConsole.serialize.serialize(),
        offset: shellConsole.offset,
        columns: shellConsole.xterm.cols,
        rows: shellConsole.xterm.rows,
      },
    }));
    away.value = true;
    await Promise.allSettled(screens.map(({ id, screen }) => terminal.SetScreen(id, screen)));
  };

  return {
    consoles: computed(() => [...consoles.values()]),
    active,
    findOpen,
    holding,
    start,
    run,
    close,
    sendFile,
    findFile,
    focusNext,
    show,
    fitConsole,
    handOver,
  };
});

/** resolveTheme returns the terminal's colors from the page theme's tokens, which xterm cannot read as variables. */
function resolveTheme(): ITheme {
  const style = getComputedStyle(document.documentElement);
  const token = (suffix: string): string => style.getPropertyValue(`--${suffix}`).trim();

  return {
    background: token("bg-0"),
    foreground: token("fg-1"),
    cursor: token("fg-1"),
    cursorAccent: token("bg-0"),
    selectionBackground: `${token("accent")}40`,
    ...Object.fromEntries(
      ANSI.flatMap((color) => [
        [color, token(`ansi-${color}`)],
        [`bright${upperFirst(color)}`, token(`ansi-bright-${color}`)],
      ]),
    ),
  };
}

/** isAppKey reports whether a key is the shortcut of a command that reaches the app from a terminal. */
function isAppKey(event: KeyboardEvent): boolean {
  const command = findByShortcut(listPressedKeys(event));

  return !!command && APP_COMMANDS.includes(command.id);
}

/** readLine returns the text of the line that holds the given row, and the cell of each UTF-16 unit of it. */
function readLine(xterm: Terminal, row: number): { text: string; cells: IBufferCellPosition[] } {
  const buffer = xterm.buffer.active;
  let first = row - 1;
  while (first > 0 && buffer.getLine(first)?.isWrapped) first--;
  let text = "";
  const cells: IBufferCellPosition[] = [];
  for (let y = first; y === first || buffer.getLine(y)?.isWrapped; y++) {
    const line = buffer.getLine(y);
    if (!line) break;
    for (let x = 0; x < line.length; x++) {
      const cell = line.getCell(x);
      // The second half of a wide character has no text of its own.
      if (!cell || cell.getWidth() === 0) continue;
      const chars = cell.getChars() || " ";
      text += chars;
      for (let unit = 0; unit < chars.length; unit++) cells.push({ x: x + 1, y: y + 1 });
    }
  }

  return { text, cells };
}

/** openAddress opens a web address in the system's browser. Only http and https addresses open. */
function openAddress(uri: string): void {
  if (/^https?:\/\//i.test(uri)) void Browser.OpenURL(uri);
}
