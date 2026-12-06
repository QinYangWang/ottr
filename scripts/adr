#!/usr/bin/env node
// adr — create ADRs, list them, and find the link between a decision and code.
//
//   adr new "<title>"                  create the next ADR from _template.md
//   adr new -s ADR-0007 "<title>"      create one that supersedes ADR-0007
//   adr list                           current ADRs (--all adds retired ones)
//   adr find ADR-0007                  the files this decision declares
//   adr find src/auth/cookie.go        the decisions that declare the file
//   adr help
//
// Command shapes follow npryce/adr-tools (new, supersede, list); `find` reads the
// `Applies to` globs an ADR declares. Not every ADR maps to files — a process or
// organization decision has no code scope, and says so instead of guessing.
//
// Plain ESM, no build step. Needs `node` and `git`, nothing else.

import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));

const USAGE = `adr — create ADRs and find the code they govern

  adr new "<title>"                  create the next ADR from _template.md
  adr new -s ADR-0007 "<title>"      create one that supersedes ADR-0007
  adr list                           current ADRs (--all adds retired ones)
  adr find ADR-0007                  the files this decision declares
  adr find src/auth/cookie.go        the decisions that declare the file
  adr help

Links come from the ADR's \`Applies to\` globs; an ADR with none governs no files.`;

function die(msg) {
  process.stderr.write(`adr: ${msg}\n`);
  process.exit(1);
}

function git(args, { allowFail = false } = {}) {
  try {
    return execFileSync("git", args, { cwd: ROOT, encoding: "utf8" });
  } catch (err) {
    if (allowFail) return "";
    die(`git ${args.join(" ")} failed: ${err.message}`);
  }
}

const ROOT = (() => {
  try {
    return execFileSync("git", ["rev-parse", "--show-toplevel"], {
      encoding: "utf8",
      stdio: ["ignore", "pipe", "ignore"],
    }).trim();
  } catch {
    return process.cwd();
  }
})();

const ADR_DIR = process.env.ADR_DIR
  ? path.resolve(process.env.ADR_DIR)
  : path.join(ROOT, "docs", "adr");

const TEMPLATE = (() => {
  const local = path.join(ADR_DIR, "_template.md");
  if (fs.existsSync(local)) return local;
  const shipped = path.join(HERE, "..", "templates", "ADR.md");
  return fs.existsSync(shipped) ? shipped : local;
})();

// ---------- helpers ----------

const pad = (n) => String(n).padStart(4, "0");
const idOf = (n) => `ADR-${pad(n)}`;
const numOf = (id) => Number.parseInt(String(id).replace(/^ADR-/i, ""), 10);

function adrFiles() {
  if (!fs.existsSync(ADR_DIR)) return [];
  return fs
    .readdirSync(ADR_DIR)
    .filter((f) => /^ADR-\d+.*\.md$/.test(f))
    .sort()
    .map((f) => path.join(ADR_DIR, f));
}

function fileFor(id) {
  const n = numOf(id);
  return adrFiles().find((f) => numOf(path.basename(f)) === n);
}

function statusOf(file) {
  const m = fs.readFileSync(file, "utf8").match(/^-\s+\*\*Status\*\*:\s*(.+)$/m);
  return m ? m[1].trim() : "?";
}

function titleOf(file) {
  const m = fs.readFileSync(file, "utf8").match(/^#\s+ADR-\d+:\s*(.+)$/m);
  return m ? m[1].trim() : path.basename(file);
}

function globsOf(file) {
  const line = fs.readFileSync(file, "utf8").match(/^-\s+\*\*Applies to\*\*:\s*(.+)$/m);
  if (!line) return [];
  return [...line[1].matchAll(/`([^`]+)`/g)]
    .map((m) => m[1].trim())
    .filter((g) => g && !g.startsWith("<"));
}

function slugify(title) {
  return title
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
}

// ** and * and ? only; enough for `Applies to` globs.
function globToRegExp(glob) {
  let re = "";
  for (let i = 0; i < glob.length; i++) {
    const c = glob[i];
    if (c === "*") {
      if (glob[i + 1] === "*") {
        const slash = glob[i + 2] === "/";
        re += slash ? "(?:.*/)?" : ".*";
        i += slash ? 2 : 1;
      } else {
        re += "[^/]*";
      }
    } else if (c === "?") {
      re += "[^/]";
    } else {
      re += c.replace(/[.+^${}()|[\]\\]/g, "\\$&");
    }
  }
  return new RegExp(`^${re}$`);
}

function trackedFiles() {
  return git(["ls-files", "-z"]).split("\0").filter(Boolean);
}

function indexRow(id, title, status, owner, date) {
  return `| ${id} | ${title} | ${status} | ${owner} | ${date} |`;
}

function readmePath() {
  return path.join(ADR_DIR, "README.md");
}

// Replace the row for `id`, or insert after the last ADR row of the index table.
function upsertIndexRow(id, { row, status } = {}) {
  const readme = readmePath();
  if (!fs.existsSync(readme)) return;
  const lines = fs.readFileSync(readme, "utf8").split("\n");
  const header = lines.findIndex((l) => /^\|\s*#\s*\|\s*Decision\s*\|/.test(l));

  const existing = lines.findIndex((l) =>
    new RegExp(`^\\|\\s*${id}\\s*\\|`).test(l),
  );

  if (existing !== -1) {
    if (status) {
      const cells = lines[existing].split("|");
      cells[3] = ` ${status} `;
      lines[existing] = cells.join("|");
    } else if (row) {
      lines[existing] = row;
    }
    fs.writeFileSync(readme, lines.join("\n"));
    return;
  }

  if (header === -1 || !row) return;
  let last = -1;
  for (let i = header + 2; i < lines.length; i++) {
    if (/^\|\s*ADR-\d+\s*\|/.test(lines[i])) last = i;
  }
  const at = last === -1 ? header + 2 : last + 1;
  lines.splice(at, 0, row);
  fs.writeFileSync(readme, lines.join("\n"));
}

// ---------- commands ----------

function cmdNew(argv) {
  let supersede = null;
  const words = [];
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === "-s" || a === "--supersede") supersede = argv[++i];
    else if (a === "-h" || a === "--help") return usage();
    else words.push(a);
  }
  const title = words.join(" ").trim();
  if (!title) die("new: a title is required");
  if (!fs.existsSync(TEMPLATE)) die(`new: no template at ${TEMPLATE}`);

  const nums = adrFiles().map((f) => numOf(path.basename(f)));
  const num = (nums.length ? Math.max(...nums) : 0) + 1;
  const id = idOf(num);
  const file = path.join(ADR_DIR, `${id}-${slugify(title) || "decision"}.md`);
  if (fs.existsSync(file)) die(`new: ${path.relative(ROOT, file)} already exists`);

  const today = new Date().toISOString().slice(0, 10);
  let body = fs
    .readFileSync(TEMPLATE, "utf8")
    .replaceAll("ADR-<NNNN>", id)
    .replaceAll("<the decision, as a sentence>", title)
    .replaceAll("<NNNN>", pad(num))
    .replaceAll("<YYYY-MM-DD>", today);

  fs.mkdirSync(ADR_DIR, { recursive: true });
  fs.writeFileSync(file, body);
  upsertIndexRow(id, { row: indexRow(id, title, "proposed", "TODO", today) });

  if (supersede) {
    const oldId = idOf(numOf(supersede));
    const oldFile = fileFor(oldId);
    if (!oldFile) die(`new: no file for ${oldId}`);
    body = body.replace(
      /^-\s+\*\*Supersedes\*\*:\s*.*$/m,
      `- **Supersedes**: ${oldId}`,
    );
    fs.writeFileSync(file, body);
    const oldText = fs
      .readFileSync(oldFile, "utf8")
      .replace(/^-\s+\*\*Status\*\*:\s*.*$/m, `- **Status**: superseded by ${id}`);
    fs.writeFileSync(oldFile, oldText);
    upsertIndexRow(oldId, { status: `superseded by ${id}` });
    process.stdout.write(`superseded ${oldId} in ${path.relative(ROOT, oldFile)}\n`);
  }

  process.stdout.write(`${path.relative(ROOT, file)}\n`);
  process.stdout.write(
    "TODO: fill the owner, requirements and options; add its row to docs/REVIEW.md\n",
  );
}

// Current means "still in force": proposed, accepted, in progress.
// Rejected, deprecated and superseded are history; `--all` shows them.
function isCurrent(status) {
  const s = status.trim().toLowerCase();
  if (/^(rejected|deprecated|superseded)/.test(s)) return false;
  return /^(proposed|accepted|in progress|in-progress)/.test(s);
}

function cmdList(argv = []) {
  const all = argv.includes("--all") || argv.includes("-a");
  const files = adrFiles();
  if (!files.length) return process.stdout.write("no ADRs yet\n");

  const rows = files.map((f) => ({
    id: path.basename(f).match(/^(ADR-\d+)/)[1],
    status: statusOf(f),
    title: titleOf(f),
  }));
  const current = rows.filter((r) => isCurrent(r.status));
  const shown = all ? rows : current;

  if (!shown.length) {
    return process.stdout.write(
      `no current ADRs (${rows.length} retired — adr list --all)\n`,
    );
  }

  for (const r of shown) {
    process.stdout.write(`${r.id.padEnd(10)} ${r.status.padEnd(28)} ${r.title}\n`);
  }
  if (!all && rows.length > current.length) {
    process.stdout.write(
      `\n${current.length} current · ${rows.length - current.length} retired — adr list --all\n`,
    );
  }
}

function cmdFind(target) {
  if (!target) die("find: pass an ADR-NNNN or a file path");

  if (/^adr-/i.test(target)) {
    const id = idOf(numOf(target));
    const file = fileFor(id);
    if (!file) die(`find: no file for ${id}`);
    process.stdout.write(`${id} — ${titleOf(file)}\n`);

    const globs = globsOf(file);
    if (!globs.length) {
      process.stdout.write(
        "\nno code scope declared — this decision does not map to files\n",
      );
      return;
    }
    const res = globs.map(globToRegExp);
    const hits = trackedFiles().filter((f) => res.some((r) => r.test(f)));
    process.stdout.write(
      `\ndeclared scope (${globs.join(", ")}):\n`,
    );
    process.stdout.write(hits.length ? hits.map((f) => `  ${f}`).join("\n") + "\n" : "  no tracked file matches\n");
    return;
  }

  const rel = target.replace(/^\.\//, "");
  const abs = path.resolve(ROOT, rel);
  if (!fs.existsSync(abs) || !fs.statSync(abs).isFile()) die(`find: no file ${rel}`);

  process.stdout.write(`ADRs that declare ${rel}\n`);
  const hits = adrFiles().filter((f) =>
    globsOf(f).some((g) => globToRegExp(g).test(rel)),
  );
  if (!hits.length) {
    process.stdout.write("  none — check the module page, or ask\n");
    return;
  }
  for (const f of hits) {
    const id = path.basename(f).match(/^(ADR-\d+)/)[1];
    process.stdout.write(`  ${id}  ${statusOf(f).padEnd(26)} ${titleOf(f)}\n`);
  }
}

function usage() {
  process.stdout.write(`${USAGE}\n`);
}

// ---------- entry ----------

const [cmd = "help", ...rest] = process.argv.slice(2);
switch (cmd) {
  case "new":
    cmdNew(rest);
    break;
  case "list":
    cmdList(rest);
    break;
  case "find":
    cmdFind(rest[0]);
    break;
  case "help":
  case "-h":
  case "--help":
    usage();
    break;
  default:
    die(`unknown command '${cmd}' — try: adr help`);
}