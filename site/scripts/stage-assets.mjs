import { copyFile, mkdir, readdir, writeFile } from "node:fs/promises";

const publicDir = new URL("../.public/", import.meta.url);
const assets = new URL("assets/", publicDir);
const docs = new URL("../../docs/assets/", import.meta.url);
await mkdir(assets, { recursive: true });
await Promise.all([
  ...((await readdir(docs))
    .filter((file) => /\.(gif|mp4|png|webp)$/.test(file))
    .map((file) => copyFile(new URL(file, docs), new URL(file, assets)))),
  copyFile(new URL("../../internal/native/icon.png", import.meta.url), new URL("icon.png", assets)),
  copyFile(new URL("../PAYDAY-LICENSE.txt", import.meta.url), new URL("PAYDAY-LICENSE.txt", publicDir)),
  ...["Libre-Franklin-OFL", "Geist-Mono-OFL"].map((name) =>
    copyFile(new URL(`../src/styles/fonts/${name}.txt`, import.meta.url), new URL(`${name}.txt`, publicDir)),
  ),
  copyFile(new URL("../src/icons/lucide/LICENSE", import.meta.url), new URL("LUCIDE-LICENSE.txt", publicDir)),
  writeFile(new URL(".nojekyll", publicDir), ""),
]);
