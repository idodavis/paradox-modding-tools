import ui from "@nuxt/ui/vite";
import tailwindcss from "@tailwindcss/vite";
import vue from "@vitejs/plugin-vue";
import wails from "@wailsio/runtime/plugins/vite";
import { readdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

function fromRoot(path: string) {
  return fileURLToPath(new URL(path, import.meta.url));
}

// The icons Go's facts name for the databases are in no file of the frontend, so the scan of its
// own sources does not find them.
const FACTS_FOLDER = fromRoot("../internal/facts");
const FACTS_ICONS = readdirSync(FACTS_FOLDER)
  .filter((name) => name.endsWith(".yaml"))
  .flatMap(
    (name) => readFileSync(`${FACTS_FOLDER}/${name}`, "utf8").match(/\bi-[a-z0-9-]+/g) ?? [],
  );

// A field is 28 or 32 high, on the editor's floor, with the accent's border and a ring around it
// while it has the keyboard.
const FIELD = {
  sizes: {
    sm: { base: "h-7 gap-2 px-2 py-0 text-12", leadingIcon: "size-3.5", trailingIcon: "size-3.5" },
    md: {
      base: "h-8 gap-2 px-2.5 py-0 text-13",
      leadingIcon: "size-3.5",
      trailingIcon: "size-3.5",
    },
  },
  variant: { outline: "bg-(--bg-0) ring-accented" },
  compoundVariants: [
    {
      color: "primary",
      variant: "outline",
      class: "focus-visible:ring-primary focus-visible:outline-2 focus-visible:outline-primary/15",
    },
    { leading: true, size: "sm", class: "ps-7.5" },
    { leading: true, size: "md", class: "ps-8" },
    // Nuxt UI changes the text size above md, and a field keeps its own.
    { fixed: false, size: "sm", class: "md:text-12" },
    { fixed: false, size: "md", class: "md:text-13" },
  ],
};

// A menu is at least 224 wide, with 10px corners, the theme's shadow and rows 30 high. A row's
// shortcut is plain words at its end, apart from its label, at every width of the app window. The
// row the keys or the pointer stand on is grey. A checked row has the accent's ground, there too,
// and its tick in the accent.
const MENU_SLOTS = {
  content: "min-w-56 rounded-tile bg-elevated shadow-(--shadow) ring-0",
  group: "p-1",
  separator: "mx-1.5 my-1",
  item: "items-center before:inset-0 before:rounded-sm data-highlighted:not-data-disabled:before:bg-accented data-[state=checked]:before:bg-primary/15 data-[state=checked]:data-highlighted:not-data-disabled:before:bg-primary/15",
  itemTrailing: "ps-6",
  itemTrailingKbds: "inline-flex shrink-0 items-center gap-1",
};
const MENU_ITEM = {
  label: "px-2.5 pt-2 pb-1 text-12 font-semibold text-highlighted",
  item: "h-7.5 gap-2.5 px-2.5 py-0 text-13",
  itemLeadingIcon: "size-3.5 text-dimmed",
  itemTrailingIcon: "size-3.5 group-data-[state=checked]:text-primary",
  itemTrailingKbdsSize: "sm",
};
const LISTBOX = {
  slots: MENU_SLOTS,
  variants: {
    size: { sm: { ...FIELD.sizes.sm, ...MENU_ITEM }, md: { ...FIELD.sizes.md, ...MENU_ITEM } },
    variant: FIELD.variant,
  },
  compoundVariants: FIELD.compoundVariants,
};
const MENU = { slots: MENU_SLOTS, variants: { size: { md: MENU_ITEM } } };

// Nuxt UI sizes a button's icons by the button's size, so each size names them.
const BUTTON_ICONS = { leadingIcon: "size-3.5", trailingIcon: "size-3.5" };

export default defineConfig({
  plugins: [
    vue(),
    tailwindcss(),
    ui({
      // The theme sets light or dark with its colors, so Nuxt UI keeps no mode of its own.
      colorMode: false,
      icon: {
        clientBundle: { icons: FACTS_ICONS, scan: { globInclude: ["**/*.{vue,ts}"] } },
      },
      ui: {
        // The names of the app's text sizes, corners and row height, so that merged classes keep
        // them.
        tv: {
          twMergeConfig: {
            extend: {
              theme: {
                text: [
                  "11",
                  "11.5",
                  "12",
                  "13",
                  "14",
                  "15",
                  "16",
                  "20",
                  "tiny",
                  "panel",
                  "panel-heading",
                ],
                radius: ["chip", "tile"],
                spacing: ["tree-row"],
              },
            },
          },
        },
        // 24, 28 and 32 high, with icons of 14 beside a label.
        button: {
          slots: { base: "font-medium disabled:opacity-45 aria-disabled:opacity-45" },
          variants: {
            size: {
              xs: { base: "h-6 gap-1.5 px-2 py-0 text-12", ...BUTTON_ICONS },
              sm: { base: "h-7 gap-1.5 px-2.5 py-0 text-12", ...BUTTON_ICONS },
              md: { base: "h-8 gap-1.5 px-3.5 py-0 text-13", ...BUTTON_ICONS },
            },
          },
          compoundVariants: [
            {
              color: "neutral",
              variant: "outline",
              class: "bg-elevated text-highlighted hover:bg-accented",
            },
            {
              color: "neutral",
              variant: "ghost",
              class: "text-toned hover:bg-accented hover:text-highlighted",
            },
            {
              color: "primary",
              variant: "solid",
              class: "text-(--accent-ink) hover:bg-primary/85",
            },
            // A button that destroys is drawn one way: dark words on red, or light ones in a light
            // theme. Nuxt UI dims the red of a soft one that is pressed or off, under those words.
            {
              color: "error",
              variant: ["solid", "soft"],
              class:
                "bg-(--red-text) text-(--bg-0) hover:bg-(--red-text)/85 active:bg-(--red-text)/85 disabled:bg-(--red-text) aria-disabled:bg-(--red-text)",
            },
            // A button of an icon alone has it at 16.
            { square: true, class: { leadingIcon: "size-4" } },
            { square: true, size: "xs", class: "w-6 justify-center px-0" },
            { square: true, size: "sm", class: "w-7 justify-center px-0" },
            { square: true, size: "md", class: "w-8 justify-center px-0" },
          ],
          defaultVariants: { color: "neutral", variant: "outline" },
        },
        input: {
          variants: { size: FIELD.sizes, variant: FIELD.variant },
          compoundVariants: FIELD.compoundVariants,
        },
        textarea: {
          variants: { variant: FIELD.variant },
          compoundVariants: FIELD.compoundVariants,
        },
        // A field's label is the text's own size and weight, and what it adds is fainter.
        formField: {
          slots: {
            label: "text-13 font-normal text-toned",
            description: "text-12 text-dimmed",
            hint: "text-12 text-dimmed",
            help: "text-12 text-dimmed",
          },
        },
        inputNumber: {
          variants: { size: { sm: { base: "h-7 text-12" }, md: { base: "h-8 text-13" } } },
          compoundVariants: FIELD.compoundVariants.filter((variant) => "fixed" in variant),
        },
        select: LISTBOX,
        selectMenu: LISTBOX,
        inputMenu: LISTBOX,
        dropdownMenu: MENU,
        contextMenu: MENU,
        // A popover and a dialog have 12px corners and the theme's shadow, with no ring.
        popover: {
          slots: { content: "overflow-hidden rounded-xl bg-elevated shadow-(--shadow) ring-0" },
        },
        // A tooltip's text wraps at 320. It stands above everything else: Nuxt UI's top layer is a
        // toast's, at 100.
        tooltip: {
          slots: {
            content:
              "z-101 h-auto max-w-80 rounded-md bg-elevated px-2 py-1 text-12 shadow-(--shadow) ring-0",
            text: "wrap-anywhere whitespace-normal",
          },
        },
        // A toast says something in the neutral color unless it is told another, with no bar of
        // the time it has left, above the status bar.
        toast: {
          slots: {
            root: "bg-elevated shadow-(--shadow) ring-0",
            title: "wrap-anywhere",
            description: "wrap-anywhere",
            progress: "hidden",
          },
          defaultVariants: { color: "neutral" },
        },
        toaster: { slots: { viewport: "mb-6" } },
        // A dialog is drawn on the sidebar's floor, its title at 16, its head 50 high with the close
        // button level with the title, and its foot 54 with its buttons at the end. Its title and
        // its description leave the close button room.
        modal: {
          slots: {
            content: "bg-muted",
            header: "min-h-12.5 px-5 py-2.5 sm:px-5",
            title: "pe-6 text-16 wrap-anywhere",
            description: "pe-6 text-13 wrap-anywhere",
            close: "top-2.25",
            footer: "min-h-13.5 justify-end px-5 py-2.5 sm:px-5",
          },
          variants: { fullscreen: { false: { content: "rounded-xl shadow-(--shadow) ring-0" } } },
          compoundVariants: [
            {
              scrollable: false,
              fullscreen: false,
              class: { content: "sm:max-h-[calc(100dvh-5rem)]" },
            },
          ],
        },
        // A tile: a box on the sidebar's floor with a ring and 10px corners.
        card: {
          slots: { root: "rounded-tile", body: "p-3 sm:p-3" },
          variants: { variant: { subtle: { root: "bg-muted ring ring-default" } } },
          defaultVariants: { variant: "subtle" },
        },
        // A banner and a tip: the text's size, a small icon.
        alert: {
          slots: { root: "gap-2.5 rounded-md p-3", title: "text-13", description: "text-13" },
          variants: { orientation: { horizontal: { root: "items-center" } } },
          compoundVariants: [{ variant: "soft", color: "neutral", class: { root: "bg-elevated" } }],
        },
        // The lists of the panels: rows that follow the panels' text size and row density, each
        // as wide as the list, lit on hover and filled with the accent while picked.
        tree: {
          slots: {
            link: "text-toned before:rounded-none",
            linkTrailing: "ps-2 text-dimmed",
          },
          variants: {
            size: {
              xs: {
                link: "h-tree-row gap-1.5 px-2 py-0 text-panel",
                linkLeadingIcon: "size-[1.1em]",
                linkTrailingIcon: "size-[1.1em]",
              },
            },
            selected: { true: { link: "before:bg-primary/15" } },
          },
          compoundVariants: [
            { selected: false, disabled: false, class: { link: "hover:before:bg-accented" } },
          ],
          defaultVariants: { color: "neutral", size: "xs" },
        },
        // A table with no rows says so at its start, as the app's other lists do.
        table: { slots: { empty: "py-3 text-start text-13 text-dimmed" } },
        // 30 by 18.
        switch: {
          slots: {
            base: "border border-accented p-0.5 data-[state=checked]:border-primary",
            thumb: "bg-(--fg-3) shadow-none data-[state=checked]:bg-(--accent-ink)",
          },
          variants: {
            size: {
              md: {
                base: "w-7.5",
                container: "h-4.5",
                thumb: "size-3 data-[state=checked]:translate-x-3",
              },
            },
          },
        },
        // A tick of 16, with its words at 12 and 18 between two in a line.
        checkbox: {
          slots: { base: "bg-(--bg-0)", indicator: "text-(--accent-ink)", label: "font-normal" },
          variants: {
            size: {
              md: { base: "size-4", icon: "size-3", container: "h-4.5", wrapper: "text-12" },
            },
          },
        },
        checkboxGroup: { slots: { fieldset: "gap-x-4.5 gap-y-1.5" } },
        // A card lights on hover, and the picked one in the accent.
        radioGroup: {
          variants: {
            variant: {
              card: {
                item: "hover:bg-accented has-data-[state=checked]:border-primary has-data-[state=checked]:bg-primary/15",
              },
            },
          },
        },
        // A search of 50, and rows of 34 that a line under the label makes 44. Half the room above and
        // below the words is their own, so that a row's picture, 30 high, leaves it at 34.
        commandPalette: {
          slots: {
            label: "flex items-center gap-2",
            item: "items-center rounded-md",
            itemWrapper: "py-0.5",
            itemLabel: "font-medium text-highlighted",
            itemDescription: "truncate text-12 text-dimmed",
            itemTrailingKbds: "inline-flex shrink-0 items-center gap-1",
            footer: "px-4 py-2",
          },
          variants: {
            // The row the keys or the pointer stand on, which Nuxt UI colors in this variant.
            active: {
              false: { item: "data-highlighted:not-data-disabled:before:bg-accented" },
            },
            size: {
              md: {
                input: "[&>input]:h-12.5 [&>input]:text-14",
                label: "px-3 pt-2.5 pb-1 text-12",
                item: "min-h-8.5 gap-3 px-2.5 py-0.5 text-13",
                itemTrailing: "gap-2",
              },
            },
          },
        },
        // A pill is a segmented control 28 high.
        tabs: {
          slots: { trigger: "font-medium", leadingIcon: "size-3.5" },
          variants: {
            size: { md: { trigger: "gap-1.5 px-2.5 py-0 text-12", leadingIcon: "size-3.5" } },
            variant: {
              pill: {
                list: "h-7 gap-0.5 rounded-md bg-muted p-0.5 ring ring-default ring-inset",
                trigger: "h-5.5 grow-0 rounded-sm text-toned",
                indicator: "inset-y-0.5 rounded-sm shadow-none",
              },
            },
          },
          compoundVariants: [
            // The picked segment, which Nuxt UI colors by the tabs' color.
            {
              color: "neutral",
              variant: "pill",
              class: {
                trigger: "data-[state=active]:text-highlighted",
                indicator: "bg-accented",
              },
            },
            {
              orientation: "horizontal",
              variant: "pill",
              class: { root: "items-start", list: "w-fit" },
            },
            // A link tab heads a panel or a pane, as tall as its head, the picked one underlined in
            // the accent.
            {
              orientation: "horizontal",
              variant: "link",
              class: {
                root: "h-full min-w-0",
                list: "-mb-0 h-full w-fit gap-0 border-b-0 p-0",
                trigger: "h-full px-2 text-13 data-[state=active]:text-highlighted",
                indicator: "bottom-0 h-0.5 bg-primary",
              },
            },
          ],
          defaultVariants: { color: "neutral" },
        },
        // 16 and 20 high.
        badge: {
          variants: {
            size: {
              sm: { base: "h-4 gap-1 rounded-chip px-1.25 py-0 text-tiny" },
              md: { base: "h-5 gap-1 rounded-chip px-1.75 py-0 text-11" },
            },
          },
          defaultVariants: { color: "neutral", variant: "soft" },
        },
        // A key cap 18 high in the sidebar's floor and its border, and at sm the plain words a
        // menu's row ends in.
        kbd: {
          base: "rounded-sm font-mono font-normal normal-case",
          variants: {
            size: {
              sm: "h-auto min-w-0 px-0 text-11",
              md: "h-4.5 min-w-4.5 px-1.25 text-tiny",
            },
          },
          compoundVariants: [
            { color: "neutral", variant: "outline", class: "bg-muted text-dimmed ring-accented" },
            { size: "sm", class: "bg-transparent ring-0" },
          ],
          defaultVariants: { color: "neutral", variant: "outline" },
        },
      },
    }),
    wails("./bindings"),
  ],
  resolve: {
    alias: {
      "@": fromRoot("./src"),
      "@events": fromRoot("./bindings/events"),
      "@internal": fromRoot("./bindings/paradox-modding-tools/internal"),
      "@repo": fromRoot(".."),
      "@services": fromRoot("./bindings/paradox-modding-tools/services"),
    },
  },
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
    // Licenses shows PMT's own license and notice, which stand beside this folder.
    fs: { allow: [fromRoot("."), fromRoot("../LICENSE"), fromRoot("../NOTICE")] },
  },
  build: { target: "esnext" },
  test: {
    include: ["src/**/*.test.ts"],
    passWithNoTests: true,
  },
});
