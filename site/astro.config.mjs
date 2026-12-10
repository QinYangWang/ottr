import { defineConfig } from "astro/config";
import tailwindcss from "@tailwindcss/vite";

export default defineConfig({
  site: "https://qinyangwang.github.io",
  base: "/ottr",
  publicDir: "./.public",
  build: { format: "file" },
  scopedStyleStrategy: "class",
  vite: { plugins: [tailwindcss()] },
});
