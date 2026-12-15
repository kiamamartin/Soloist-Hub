// Prints the licences of everything compiled into the binary, which must be
// shipped with it. Run through `make dist`. Web packages are listed with their
// whole runtime dependency tree, so some may not be in the bundle.
import { execFileSync } from "node:child_process";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";

const root = join(import.meta.dirname, "..");
const missing = [];

function add(name, dir) {
  const files = readdirSync(dir).filter((f) =>
    /^(licen[cs]e|copying|notice|patents)([.-]|$)/i.test(f),
  );
  if (!files.some((f) => !/^(notice|patents)/i.test(f))) missing.push(name);
  console.log(`${"=".repeat(78)}\n${name}\n${"=".repeat(78)}\n`);
  for (const f of files.sort())
    console.log(readFileSync(join(dir, f), "utf8").trim() + "\n");
}

const go = (...args) =>
  execFileSync("go", args, { cwd: root, encoding: "utf8" }).trim();

console.log("soloist-hub contains the following third-party software.\n");
add(`Go ${go("env", "GOVERSION")}`, go("env", "GOROOT"));
const modules = go(
  "list",
  "-deps",
  "-f",
  "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}",
  "./cmd/soloist-hub",
);
for (const line of [...new Set(modules.split("\n"))].filter(Boolean).sort())
  add(...line.split("\t"));

const read = (dir) =>
  JSON.parse(readFileSync(join(dir, "package.json"), "utf8"));
const packages = new Map();
function visit(name, from) {
  let dir = from;
  while (!existsSync(join(dir, "node_modules", name, "package.json"))) {
    if (dir === dirname(dir)) throw new Error(`${name} is not installed`);
    dir = dirname(dir);
  }
  dir = join(dir, "node_modules", name);
  const pkg = read(dir);
  const id = `${pkg.name} ${pkg.version}`;
  if (packages.has(id)) return;
  packages.set(id, [dir, pkg.license]);
  for (const dep of Object.keys(pkg.dependencies ?? {})) visit(dep, dir);
}
const web = join(root, "web");
for (const name of Object.keys(read(web).dependencies)) visit(name, web);
for (const [id, [dir, license]] of [...packages].sort(([a], [b]) =>
  a < b ? -1 : 1,
))
  add(`${id} (${license})`, dir);

if (missing.length) {
  // These declare a licence in package.json but ship no text.
  console.error(`no licence file: ${missing.join(", ")}`);
  if (missing.some((m) => !/\(.+\)$/.test(m))) process.exit(1);
}
