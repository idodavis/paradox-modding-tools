import { Events } from "@wailsio/runtime";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Format, Hiding } from "@internal/engine/game/models";
import type { Place } from "@services/workspace/models";
import { inApp } from "../../vitest.setup";
import { useEditorStore } from "./editor";
import { THIS_WINDOW, useWindowsStore, type WindowState } from "./windows";

const channels = vi.hoisted(() => new Map<string, EventTarget>());
vi.mock("@vueuse/core", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@vueuse/core")>();
  const { shallowRef } = await import("vue");

  return {
    ...actual,
    useBroadcastChannel: ({ name }: { name: string }) => {
      const channel = channels.get(name) ?? new EventTarget();
      channels.set(name, channel);

      return { channel: shallowRef(channel), post: vi.fn() };
    },
  };
});

/** stores makes the windows store, with the editor store it reads. */
function stores() {
  vi.mocked(Events.On).mockClear();

  return inApp(() => ({ editor: useEditorStore(), windows: useWindowsStore() }));
}

/** announce has a window announce what it holds on the channel every window hears. */
function announce(state: WindowState): void {
  channels
    .get("pmt.windows")
    ?.dispatchEvent(new MessageEvent("message", { data: { type: "state", state } }));
}

/** handlerOf returns the handler the store registered for a Wails event. */
function handlerOf(event: string): (message: { data: unknown }) => void {
  const call = vi.mocked(Events.On).mock.calls.find(([name]) => name === event);
  if (!call) throw new Error(`no handler for ${event}`);

  return call[1] as (message: { data: unknown }) => void;
}

describe("the windows", () => {
  beforeEach(() => channels.clear());

  it("is named by its URL", () => {
    expect(THIS_WINDOW).toBe("main");
  });

  it("finds the window that holds a file, and lists the windows open", () => {
    const { windows } = stores();
    announce({ name: "editor:1", files: ["a"], active: null, folder: "" });
    announce({ name: "files:/mod/sub", files: [], active: null, folder: "/mod/sub" });
    announce({ name: "page:health", files: [], active: null, folder: "" });
    expect(windows.holderOf("a")).toBe("editor:1");
    expect(windows.holderOf("other")).toBe("");
    expect(windows.listWindows()).toEqual(["main", "editor:1", "files:/mod/sub", "page:health"]);
  });

  it("answers its own name for a file open in its own editor", () => {
    const { editor, windows } = stores();
    const place: Place = {
      path: "m",
      foldedPath: "m",
      relativePath: "m",
      name: "m",
      folder: "",
      origin: "mod",
      stage: "",
      format: Format.FormatScript,
      root: "/mod",
      database: "",
      readOnly: false,
      isDir: false,
      missing: false,
      drawable: false,
      readme: "",
      language: "plaintext",
      hiding: Hiding.$zero,
      hider: "",
    };
    editor.show(place);
    expect(windows.holderOf("m")).toBe("main");
  });

  it("forgets a window once it has closed", () => {
    const { windows } = stores();
    announce({ name: "editor:1", files: ["a"], active: null, folder: "" });
    handlerOf("app:window-closed")({ data: "editor:1" });
    expect(windows.holderOf("a")).toBe("");
  });
});
