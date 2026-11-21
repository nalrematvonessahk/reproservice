import { readFileSync } from "node:fs";

const path = process.argv[2] ?? "docs/ux-pilot/results.csv";

function parseCsv(text) {
  const rows = [];
  let row = [];
  let field = "";
  let quoted = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted) {
      if (c === '"' && text[i + 1] === '"') {
        field += '"';
        i++;
      } else if (c === '"') {
        quoted = false;
      } else {
        field += c;
      }
    } else if (c === '"') {
      quoted = true;
    } else if (c === ",") {
      row.push(field);
      field = "";
    } else if (c === "\n" || c === "\r") {
      if (c === "\r" && text[i + 1] === "\n") i++;
      row.push(field);
      field = "";
      if (row.some((v) => v !== "")) rows.push(row);
      row = [];
    } else {
      field += c;
    }
  }
  row.push(field);
  if (row.some((v) => v !== "")) rows.push(row);
  return rows;
}

function median(values) {
  if (values.length === 0) return null;
  const sorted = [...values].sort((a, b) => a - b);
  const mid = Math.floor(sorted.length / 2);
  return sorted.length % 2 ? sorted[mid] : (sorted[mid - 1] + sorted[mid]) / 2;
}

let text;
try {
  text = readFileSync(path, "utf8");
} catch {
  console.error(`Cannot read ${path}`);
  process.exit(2);
}

const [header, ...data] = parseCsv(text);
const records = data.map((cells) => Object.fromEntries(header.map((name, i) => [name, (cells[i] ?? "").trim()])));
const allowed = ["success", "success_with_hint", "fail"];
const problems = [];

records.forEach((r, i) => {
  const line = i + 2;
  if (!r.participant) problems.push(`line ${line}: participant is empty`);
  if (!allowed.includes(r.outcome)) problems.push(`line ${line}: outcome must be one of ${allowed.join(", ")}`);
});
const ids = records.map((r) => r.participant).filter(Boolean);
if (new Set(ids).size !== ids.length) problems.push("participant codes are not unique");

const counts = Object.fromEntries(allowed.map((o) => [o, records.filter((r) => r.outcome === o).length]));
console.log(`participants: ${records.length}`);
for (const o of allowed) console.log(`${o}: ${counts[o]}`);

const points = ["t_scenario_s", "t_run_s", "t_find_violation_s", "t_reduce_s", "t_export_s"];
for (const p of points) {
  const values = records.map((r) => Number(r[p])).filter((v) => Number.isFinite(v) && v > 0);
  const m = median(values);
  console.log(`${p}: reached by ${values.length} of ${records.length}, median ${m === null ? "n/a" : m + " s"}`);
}

if (problems.length > 0) {
  console.log("");
  for (const p of problems) console.log(`problem: ${p}`);
  console.log("NFR05: cannot be decided until the problems above are fixed");
  process.exit(1);
}
if (records.length < 5) {
  console.log(`NFR05: pilot incomplete, ${records.length} of 5 participants`);
  process.exit(1);
}
console.log(counts.success >= 4 ? `NFR05: met (${counts.success} of ${records.length} succeeded)` : `NFR05: not met (${counts.success} of ${records.length} succeeded)`);
