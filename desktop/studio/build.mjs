import { build } from "vite";
import { cp, readFile, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
const path = (name) => fileURLToPath(new URL(name, import.meta.url));
await build({
  root: path("."),
  base: "./",
  configFile: false,
  resolve: {
    dedupe: [
      "react",
      "react-dom",
      "lucide-react",
      "react-markdown",
      "remark-gfm",
    ],
  },
  esbuild: { jsx: "automatic" },
  build: { outDir: path("../dist/v9"), emptyOutDir: true },
});
await cp(path("../ui"), path("../dist"), { recursive: true });
// Reuse the native panels in a single WebView. Keep relative icon URLs valid.
const output=path("../dist/v9/index.html")
const shell=await readFile(path("../ui/index.html"),"utf8")
const body=shell.slice(shell.indexOf("<body>")+6,shell.lastIndexOf("</body>"))
const index=(await readFile(output,"utf8"))
 .replace("<head>",'<head><base href="../"><link rel="stylesheet" href="style.css"><link rel="stylesheet" href="layout.css">')
 .replaceAll('"./assets/', '"v9/assets/')
 .replace("</body>",'<div id="native-tools" hidden>'+body+'</div></body>')
await writeFile(output,index)

