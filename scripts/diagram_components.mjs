// Writes the container diagram (docs/07-architecture.md, "Containers") as draw.io and SVG with
// the same geometry, so the editable file and the image cannot drift.
//
//   node scripts/diagram_components.mjs
//
// Output: diagrams/03-components.{drawio,svg} and diagrams/en/03-components.{drawio,svg}.
import { writeFileSync } from "node:fs";

const W = 1200;
const H = 770;
const TITLE = "Container diagram: architecture v2 with gRPC (11 December 2026)";

// Zones are dashed frames; boxes are components. Lines of text are separated by "\n".
const zones = [
  { id: "z-host", x: 20, y: 70, w: 1160, h: 140, label: "Host: 127.0.0.1 only" },
  {
    id: "z-net",
    x: 20,
    y: 250,
    w: 1160,
    h: 500,
    label: "Compose stand: repro-net is internal: true; only the controller's :7000 is published, on 127.0.0.1",
  },
];

const boxes = [
  { id: "ui", x: 330, y: 105, w: 220, h: 80, text: "Web UI\nReact + TypeScript, :8080" },
  { id: "cli", x: 650, y: 105, w: 220, h: 80, text: "reprocli / CI\nexit-code contract (FR14)" },
  {
    id: "controller",
    x: 420,
    y: 290,
    w: 360,
    h: 170,
    text: "controller (Go)\nREST :7000 · gRPC EventIngest :7001\n\norchestrator · workload\nrunner: reset + fence · oracle\nreducer · metadata store",
  },
  { id: "meta", x: 940, y: 335, w: 220, h: 80, text: "postgres-meta\nscenarios, runs, events" },
  { id: "testdb", x: 40, y: 335, w: 220, h: 80, text: "test-app Postgres\nwritten by the system under test" },
  {
    id: "proxy",
    x: 420,
    y: 560,
    w: 360,
    h: 140,
    text: "proxy (Go)\nHTTP data :9000\ngRPC data: one listener per target\ngRPC ProxyControl :9001",
  },
  { id: "caller", x: 40, y: 590, w: 220, h: 80, text: "calling service\norders · booking · transfer" },
  { id: "callee", x: 940, y: 590, w: 220, h: 80, text: "called service\npayments · inventory\nhotel · ledger" },
];

const edges = [
  { id: "e-ui", from: [440, 185], to: [530, 290], label: "REST (OpenAPI)", at: [445, 240] },
  { id: "e-cli", from: [760, 185], to: [670, 290], label: "REST (OpenAPI)", at: [760, 240] },
  { id: "e-meta", from: [780, 375], to: [940, 375], label: "SQL", at: [860, 365] },
  { id: "e-test", from: [420, 375], to: [260, 375], label: "reset · fence · oracle", at: [340, 365] },
  { id: "e-ctl", from: [560, 460], to: [560, 560], label: "gRPC ProxyControl", at: [490, 515] },
  { id: "e-ing", from: [640, 560], to: [640, 460], label: "gRPC EventIngest", at: [712, 515] },
  { id: "e-in", from: [260, 630], to: [420, 630], label: "HTTP / unary gRPC", at: [340, 620] },
  { id: "e-out", from: [780, 630], to: [940, 630], label: "HTTP / unary gRPC", at: [860, 620] },
];

const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

function svg() {
  const out = [];
  out.push(`<svg xmlns="http://www.w3.org/2000/svg" width="${W}" height="${H}" viewBox="0 0 ${W} ${H}">`);
  out.push(`<defs><marker id="a" markerWidth="10" markerHeight="10" refX="9" refY="3" orient="auto"><path d="M0,0 L9,3 L0,6" fill="#547089"/></marker></defs>`);
  out.push(`<rect width="${W}" height="${H}" fill="#f6f8fc"/>`);
  out.push(`<text x="40" y="45" font-family="Arial" font-size="24" font-weight="bold" fill="#102b45">${esc(TITLE)}</text>`);
  for (const z of zones) {
    out.push(`<rect x="${z.x}" y="${z.y}" width="${z.w}" height="${z.h}" rx="8" fill="none" stroke="#8ba6bc" stroke-width="1.5" stroke-dasharray="6 4"/>`);
    out.push(`<text x="${z.x + 12}" y="${z.y + 22}" font-family="Arial" font-size="14" fill="#354f66">${esc(z.label)}</text>`);
  }
  for (const e of edges) {
    out.push(`<path d="M ${e.from[0]} ${e.from[1]} L ${e.to[0]} ${e.to[1]}" fill="none" stroke="#547089" stroke-width="2" marker-end="url(#a)"/>`);
    out.push(`<text x="${e.at[0]}" y="${e.at[1]}" text-anchor="middle" font-family="Arial" font-size="13" fill="#354f66" style="paint-order:stroke;stroke:#f6f8fc;stroke-width:5">${esc(e.label)}</text>`);
  }
  for (const b of boxes) {
    out.push(`<rect x="${b.x}" y="${b.y}" width="${b.w}" height="${b.h}" rx="10" fill="#eaf0fa" stroke="#8ba6bc" stroke-width="1.5"/>`);
    const lines = b.text.split("\n");
    const lh = 19;
    const top = b.y + b.h / 2 - ((lines.length - 1) * lh) / 2 + 5;
    lines.forEach((line, i) => {
      if (!line) return;
      const weight = i === 0 ? ` font-weight="bold"` : "";
      const size = i === 0 ? 17 : 14;
      out.push(`<text x="${b.x + b.w / 2}" y="${top + i * lh}" text-anchor="middle" font-family="Arial" font-size="${size}"${weight} fill="#102b45">${esc(line)}</text>`);
    });
  }
  out.push("</svg>");
  return out.join("\n") + "\n";
}

function drawio() {
  const cells = ['<mxCell id="0" />', '<mxCell id="1" parent="0" />'];
  cells.push(`<mxCell id="title" value="${esc(TITLE)}" style="text;html=0;fontSize=24;fontStyle=1;align=left;" vertex="1" parent="1"><mxGeometry as="geometry" x="40" y="20" width="900" height="35" /></mxCell>`);
  for (const z of zones) {
    cells.push(`<mxCell id="${z.id}" value="${esc(z.label)}" style="rounded=1;arcSize=2;dashed=1;fillColor=none;strokeColor=#8ba6bc;html=0;fontSize=14;align=left;verticalAlign=top;spacingLeft=10;" vertex="1" parent="1"><mxGeometry as="geometry" x="${z.x}" y="${z.y}" width="${z.w}" height="${z.h}" /></mxCell>`);
  }
  for (const b of boxes) {
    cells.push(`<mxCell id="${b.id}" value="${esc(b.text).replace(/\n/g, "&#10;")}" style="rounded=1;whiteSpace=wrap;html=0;fillColor=#eaf0fa;strokeColor=#8ba6bc;fontSize=14;" vertex="1" parent="1"><mxGeometry as="geometry" x="${b.x}" y="${b.y}" width="${b.w}" height="${b.h}" /></mxCell>`);
  }
  for (const e of edges) {
    cells.push(`<mxCell id="${e.id}" value="${esc(e.label)}" style="endArrow=block;html=0;rounded=0;fontSize=13;" edge="1" parent="1"><mxGeometry as="geometry" relative="1"><mxPoint as="sourcePoint" x="${e.from[0]}" y="${e.from[1]}" /><mxPoint as="targetPoint" x="${e.to[0]}" y="${e.to[1]}" /></mxGeometry></mxCell>`);
  }
  return `<mxfile host="app.diagrams.net"><diagram name="Container diagram" id="03-components"><mxGraphModel dx="${W}" dy="${H}" grid="1" page="1" pageWidth="${W}" pageHeight="${H}"><root>${cells.join("")}</root></mxGraphModel></diagram></mxfile>\n`;
}

for (const dir of ["diagrams", "diagrams/en"]) {
  writeFileSync(`${dir}/03-components.svg`, svg());
  writeFileSync(`${dir}/03-components.drawio`, drawio());
}
