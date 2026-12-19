import ui from "@nuxt/ui/vite";
import tailwindcss from "@tailwindcss/vite";
import vue from "@vitejs/plugin-vue";
import wails from "@wailsio/runtime/plugins/vite";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

function fromRoot(path: string) {
  return fileURLToPath(new URL(path, import.meta.url));
}

// A field is 28 or 32 high, on the editor's floor.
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
    { color: "primary", variant: "outline", class: "outline-primary/15 focus-visible:outline-2" },
    { leading: true, size: "sm", class: "ps-7.5" },
    { leading: true, size: "md", class: "ps-8" },
    // Nuxt UI changes the text size above md, and a field keeps its own.
    { fixed: false, size: "sm", class: "md:text-12" },
    { fixed: false, size: "md", class: "md:text-13" },
  ],
};

// A menu has 8px corners, the theme's shadow and rows 28 high.
const MENU_SLOTS = {
  content: "rounded-lg bg-elevated shadow-(--shadow) ring-0",
  group: "p-1",
  separator: "mx-1.5 my-1",
  item: "items-center before:inset-0 before:rounded-sm data-highlighted:not-data-disabled:before:bg-(--accent-soft)",
};
const MENU_ITEM = {
  label: "px-2.5 pt-2 pb-1 text-11 font-medium text-dimmed",
  item: "h-7 gap-2.5 px-2.5 py-0 text-13",
  itemLeadingIcon: "size-3.5 text-dimmed",
  itemTrailingIcon: "size-3.5",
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

export default defineConfig({
  plugins: [
    vue(),
    tailwindcss(),
    ui({
      // The theme sets light or dark with its colors, so Nuxt UI keeps no mode of its own.
      colorMode: false,
      icon: { clientBundle: { scan: { globInclude: ["**/*.{vue,ts}"] } } },
      ui: {
        // The names of the app's text sizes and corners, so that merged classes keep them.
        tv: {
          twMergeConfig: {
            extend: {
              theme: {
                text: ["11", "11.5", "12", "13", "14", "16", "18", "20", "tiny"],
                radius: ["chip", "tile"],
              },
            },
          },
        },
        // 24, 28 and 32 high, with icons of 14.
        button: {
          slots: { leadingIcon: "size-3.5", trailingIcon: "size-3.5" },
          variants: {
            size: {
              xs: { base: "h-6 gap-1.5 px-2 py-0 text-12" },
              sm: { base: "h-7 gap-1.5 px-2.5 py-0 text-12" },
              md: { base: "h-8 gap-1.5 px-3.5 py-0 text-13" },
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
            { color: "error", variant: "soft", class: "bg-(--red-soft) hover:bg-(--red-soft)" },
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
        inputNumber: {
          variants: { size: { sm: { base: "h-7 text-12" }, md: { base: "h-8 text-13" } } },
        },
        select: LISTBOX,
        selectMenu: LISTBOX,
        dropdownMenu: MENU,
        contextMenu: MENU,
        // A popover and a dialog have 12px corners and the theme's shadow, with no ring.
        popover: {
          slots: { content: "overflow-hidden rounded-xl bg-elevated shadow-(--shadow) ring-0" },
        },
        toast: { slots: { root: "shadow-(--shadow) ring-0" } },
        modal: {
          slots: { content: "bg-elevated" },
          variants: { fullscreen: { false: { content: "rounded-xl shadow-(--shadow) ring-0" } } },
        },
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
        checkbox: {
          slots: { base: "bg-(--bg-0)", indicator: "text-(--accent-ink)" },
          variants: { size: { md: { base: "size-4", icon: "size-3", container: "h-4.5" } } },
        },
        // A search of 45 and rows of 32.
        commandPalette: {
          slots: {
            label: "font-medium text-dimmed",
            item: "items-center",
            itemLeadingIcon: "text-dimmed",
            footer: "px-3.5 py-2",
          },
          variants: {
            size: {
              md: {
                input: "[&>input]:h-11.25 [&>input]:text-14",
                label: "px-2.5 pt-2 pb-1 text-11",
                item: "min-h-8 gap-2.5 px-3 py-1 text-13",
                itemLeadingIcon: "size-3.5",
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
                trigger: "h-5.5 grow-0 rounded-sm text-toned data-[state=active]:text-highlighted",
                indicator: "inset-y-0.5 rounded-sm bg-accented shadow-none",
              },
            },
          },
          compoundVariants: [
            {
              orientation: "horizontal",
              variant: "pill",
              class: { root: "items-start", list: "w-fit" },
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
        kbd: {
          base: "rounded-sm font-mono normal-case",
          variants: { size: { md: "h-4.5 min-w-4.5 px-1.25 text-tiny" } },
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
