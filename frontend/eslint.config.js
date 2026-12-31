import { readdirSync } from "node:fs";
import path from "node:path";

import stylistic from "@stylistic/eslint-plugin";
import prettier from "@vue/eslint-config-prettier/skip-formatting";
import { defineConfigWithVueTs, vueTsConfigs } from "@vue/eslint-config-typescript";
import pluginVue from "eslint-plugin-vue";

const PAGES = readdirSync(path.join(import.meta.dirname, "src/pages"));

// A page imports from stores/, queries/, lib/, components/ and its own folder. components/, queries/ and lib/ import no
// page. The frame and the stores reach a page through the router, and read the editor modules of Code alone.
const imports = (files, patterns) => ({
  files,
  rules: { "no-restricted-imports": ["error", { patterns }] },
});
const pageImports = (page, depth) => {
  const up = "\\.\\./".repeat(depth);

  return imports(
    [`src/pages/${page}/${"*/".repeat(depth - 1)}*.{ts,vue}`],
    [
      {
        regex: `^(${up}\\.\\./|@/)app/.*\\.vue$`,
        message: "a page never imports the frame's components",
      },
      {
        regex: `^(${up}|@/pages/)(?!${page}/)[a-z]+/`,
        message: "a page never imports another page's folder",
      },
    ],
  );
};

export default defineConfigWithVueTs(
  { ignores: ["bindings/**", "dist/**", "auto-imports.d.ts", "components.d.ts"] },
  pluginVue.configs["flat/recommended"],
  vueTsConfigs.recommendedTypeChecked,
  {
    plugins: { "@stylistic": stylistic },
    rules: {
      "vue/no-mutating-props": "error",
      "@typescript-eslint/no-floating-promises": "error",
      "@typescript-eslint/no-non-null-assertion": "error",
      "@typescript-eslint/consistent-type-definitions": ["error", "interface"],
      "@stylistic/padding-line-between-statements": [
        "error",
        { blankLine: "always", prev: "*", next: "return" },
        { blankLine: "always", prev: "multiline-block-like", next: "*" },
      ],
    },
  },
  ...PAGES.flatMap((page) => [1, 2].map((depth) => pageImports(page, depth))),
  imports(
    ["src/components/**/*.{ts,vue}", "src/queries/**", "src/lib/**"],
    [
      {
        regex: "^(\\.\\./|@/)(pages/|app/(?!pages$))",
        message: "components, queries and lib import no page or frame module",
      },
    ],
  ),
  imports(
    ["src/stores/**", "src/app/**"],
    [
      {
        regex: "^(\\.\\./|@/)pages/(?!code/editor/|\\w+/help$)",
        message: "the frame and the stores reach a page only through its row in app/pages.ts",
      },
    ],
  ),
  prettier,
);
