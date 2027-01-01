import { useQueryCache } from "@pinia/colada";
import { describe, expect, it } from "vitest";

import { THIS_WINDOW } from "@/app/windows";
import { layoutQuery } from "@/queries/app";
import { Format, Hiding } from "@internal/engine/game/models";
import type { Place } from "@services/workspace/models";
import { inApp } from "../../vitest.setup";
import { useEditorStore } from "./editor";
import { useWindowsStore } from "./windows";

/** Makes the windows store and the editor store it reads, with a way to say what Go lists. */
function stores() {
  return inApp(() => {
    const cache = useQueryCache();
    const list = (names: string[], files: Record<string, string> = {}) => {
      const parts = Object.entries(files).map(([name, key]) => [
        name,
        { groups: null, file: "", paths: { [key]: key } },
      ]);
      cache.setQueryData(layoutQuery.key, {
        workspaceId: "",
        appWindows: Object.fromEntries(names.map((name) => [name, ""])),
        parts: Object.fromEntries(parts),
        left: { groups: null, file: "", paths: null },
        places: {},
      });
    };

    return { editor: useEditorStore(), windows: useWindowsStore(), list };
  });
}

describe("the windows", () => {
  it("is named by its URL", () => {
    expect(THIS_WINDOW).toBe("main");
  });

  it("finds the window that holds a file, and lists the windows open", () => {
    const { windows, list } = stores();
    list(["main", "editor:1", "files:/mod/sub", "health"], { "editor:1": "a" });
    expect(windows.holderOf("a")).toBe("editor:1");
    expect(windows.holderOf("other")).toBe("");
    expect(windows.listWindows()).toEqual(["main", "editor:1", "files:/mod/sub", "health"]);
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
    const { windows, list } = stores();
    list(["main", "editor:1"], { "editor:1": "a" });
    list(["main"]);
    expect(windows.holderOf("a")).toBe("");
  });
});
