import svelte from "eslint-plugin-svelte";
import tseslint from "typescript-eslint";

export default tseslint.config(
  { ignores: ["dist/", "node_modules/"] },
  ...tseslint.configs.recommended,
  ...svelte.configs["flat/recommended"],
  {
    files: ["**/*.svelte", "**/*.svelte.ts"],
    languageOptions: { parserOptions: { parser: tseslint.parser } },
    // svelte-check knows the browser's globals; this rule doesn't.
    rules: { "no-undef": "off" },
  },
  {
    // Hash routes need no resolve(); that rule is for SvelteKit.
    rules: { "svelte/no-navigation-without-resolve": "off" },
  },
);
