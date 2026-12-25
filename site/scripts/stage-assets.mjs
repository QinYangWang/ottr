import { copyFile, mkdir, readdir, rm, writeFile } from "node:fs/promises";

const publicDir = new URL("../.public/", import.meta.url);
const assets = new URL("assets/", publicDir);
const freshAssets = new URL("../site-assets/", import.meta.url);
await rm(publicDir, { recursive: true, force: true });
await mkdir(assets, { recursive: true });
await Promise.all([
  ...(await readdir(freshAssets))
    .filter((file) => file.endsWith(".webp"))
    .map((file) => copyFile(new URL(file, freshAssets), new URL(file, assets))),
  copyFile(new URL("../../internal/native/icon.png", import.meta.url), new URL("icon.png", assets)),
  copyFile(new URL("../PAYDAY-LICENSE.txt", import.meta.url), new URL("PAYDAY-LICENSE.txt", publicDir)),
  copyFile(new URL("../src/icons/hugeicons/LICENSE", import.meta.url), new URL("HUGEICONS-LICENSE.txt", publicDir)),
  ...["Libre-Franklin-OFL"].map((name) =>
    copyFile(new URL(`../src/styles/fonts/${name}.txt`, import.meta.url), new URL(`${name}.txt`, publicDir)),
  ),
  writeFile(new URL(".nojekyll", publicDir), ""),
]);
