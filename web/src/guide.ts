// Guided demo: the script of the walkthrough and the geometry of its card. No React here,
// so both can be tested on their own. The component is components/Guide.tsx.
import { msg, t } from "./i18n";
import { isTerminalState } from "./types";
import type { ReduceResult, Run, Scenario } from "./types";

export const GUIDE_SCENARIO = "multi-fault-demo";
export const GUIDE_EXAMPLE_KEY = "multi-fault";

// Every place a request or a result can pass through, in the order of the path.
export const PLACES = [
  msg("Browser"),
  msg("Controller"),
  msg("Orders"),
  msg("Proxy"),
  msg("Payments"),
  msg("Inventory"),
  msg("Database"),
] as const;
export type Place = (typeof PLACES)[number];

// What the last comparison on the Verify fix step ran with and how its runs ended.
export interface CompareOutcome {
  activeIds: string[];
  runs: Run[];
}

export interface GuideContext {
  scenario: Scenario | null;
  run: Run | null;
  reduction: ReduceResult | null;
  reduceFailed: boolean;
  comparison: CompareOutcome | null;
}

// A marked text, or a function that returns an already translated one.
type Text = string | ((c: GuideContext) => string);

export interface GuideStep {
  id: string;
  // Page and workflow step the target lives on; the app opens them when the step starts.
  route: "load" | "workbench";
  view?: number;
  // data-guide value; several elements may share a value and are outlined together, and an element may carry several values.
  target?: string;
  title: string;
  what: Text;
  where: Text;
  why: Text;
  path: Place[];
  // An action step has `task` and `done`: it continues by itself once the action succeeded.
  task?: string;
  done?: (c: GuideContext) => boolean;
  // Set when the action ended in a way the following steps could not explain truthfully.
  problem?: (c: GuideContext) => string | null;
}

const reproduced = (c: GuideContext) => c.run?.state === "COMPLETED" && c.run.outcome === "ORIGINAL_FAILURE";
const minimal = (c: GuideContext) => c.reduction !== null && (c.reduction.confirmed ?? true) && c.reduction.one_minimal === true;
const cleanComparison = (c: GuideContext) =>
  c.comparison !== null &&
  c.comparison.activeIds.length === 0 &&
  c.comparison.runs.length > 0 &&
  c.comparison.runs.every((r) => r.state === "COMPLETED" && r.outcome === "PASS");

export const GUIDE_STEPS: GuideStep[] = [
  {
    id: "problem",
    route: "load",
    title: msg("A customer pays once and is charged twice"),
    what: msg("A shop has three services: orders, payments and inventory. Payments takes the money, but its answer gets lost on the way back. Orders sees no answer, tries again, and payments charges a second time."),
    where: msg("The failure sits between two services, so a test of either service alone does not show it."),
    why: msg("A lost answer is rare and hard to catch twice. This demo reproduces it on demand, finds its cause and saves the evidence."),
    path: ["Orders", "Proxy", "Payments"],
  },
  {
    id: "scenario",
    route: "load",
    target: "scenario",
    title: msg("The scenario describes the failure"),
    what: msg("The file names the rule that must hold (invariant_id) and the faults to inject (interventions). Each fault has a selector: from which service, to which service, which path, which attempt."),
    where: msg("It is plain JSON, so it can live in the repository next to the code it tests."),
    why: msg("An exact selector makes the test repeatable: the fault hits the same request every time instead of a random one."),
    path: ["Browser"],
  },
  {
    id: "load",
    route: "load",
    target: "load",
    title: msg("Load it into the controller"),
    what: msg("The controller checks the file and stores it as a new version."),
    where: msg("The browser sends the JSON to the controller on 127.0.0.1. Nothing leaves this machine."),
    why: msg("A stored version does not change, so every later run and comparison uses exactly the same scenario."),
    path: ["Browser", "Controller"],
    task: msg("Press Validate & load scenario"),
    done: (c) => c.scenario?.id === GUIDE_SCENARIO,
    problem: (c) =>
      c.scenario && c.scenario.id !== GUIDE_SCENARIO ? t("This guide explains {id}. Choose that example and load it.", { id: GUIDE_SCENARIO }) : null,
  },
  {
    id: "faults",
    route: "workbench",
    view: 0,
    target: "faults",
    title: msg("Two faults, and only one is guilty"),
    what: msg("The first fault drops the answer from payments after the charge has gone through. The second one slows inventory down by 50 ms."),
    where: msg("The first acts between orders and payments, the second between orders and inventory. Both act on the first attempt only."),
    why: msg("Real incidents come with noise. The second fault is that noise, and the platform has to find this out by testing."),
    path: ["Orders", "Proxy", "Payments", "Inventory"],
  },
  {
    id: "run",
    route: "workbench",
    view: 0,
    target: "start",
    title: msg("Run the failure"),
    what: msg("One click resets the test data, sends one checkout and checks the rule."),
    where: msg("The controller resets the database and calls orders. Orders calls payments and inventory through the proxy, and the proxy injects the faults."),
    why: msg("The reset comes first so that nothing from an earlier run can affect the result."),
    path: ["Browser", "Controller", "Orders", "Proxy", "Payments", "Inventory", "Database"],
    task: msg("Press Start run"),
    done: reproduced,
    problem: (c) =>
      c.run && isTerminalState(c.run.state) && !reproduced(c)
        ? t("This run ended without the original failure, so there is nothing to explain yet. Start a new run with both faults selected.")
        : null,
  },
  {
    id: "verdict",
    route: "workbench",
    view: 0,
    target: "verdict",
    title: msg("The rule was broken"),
    what: (c) => t("The verdict and its reason: {reason}. The rule allows one successful payment per order.", { reason: c.run?.stop_reason || t("the invariant was violated") }),
    where: msg("The check is a query to the shop's own database after the checkout has finished."),
    why: msg("An HTTP 200 does not prove that the order is right. The database shows what really happened to the money."),
    path: ["Controller", "Database"],
  },
  {
    id: "lanes",
    route: "workbench",
    view: 0,
    target: "lanes",
    title: msg("How one order became two charges"),
    what: msg("Read from left to right. Payments answers the first charge with 200. The proxy drops that answer. Orders sends the charge again, and payments answers 200 again."),
    where: msg("Each horizontal line is a service and each vertical mark is a message between two of them. Amber marks are the faults we injected."),
    why: msg("The order of events matters. If the proxy had returned an error before the charge, no money would have moved and the retry would have been safe."),
    path: ["Orders", "Proxy", "Payments"],
  },
  {
    id: "detail",
    route: "workbench",
    view: 0,
    target: "detail",
    title: msg("From the fault to the violation"),
    what: msg("The cause chain of the selected event: the fault that acted on it and what followed. Click another mark on the lanes to see its chain."),
    where: msg("The proxy recorded these events while the checkout was running and sent them to the controller."),
    why: msg("A verdict without evidence is hard to trust. Here the conclusion leads back to recorded requests."),
    path: ["Proxy", "Controller", "Browser"],
  },
  {
    id: "reduce",
    route: "workbench",
    view: 1,
    target: "reduce",
    title: msg("Find the real cause"),
    what: msg("The platform repeats the run with smaller sets of faults and keeps a smaller set only if the same rule still breaks."),
    where: msg("Every candidate is a full run: reset, checkout, check. The algorithm is ddmin, a known method for shrinking failing inputs."),
    why: msg("With two faults you could guess. With ten you could not, and a developer needs the cause without the noise."),
    path: ["Controller", "Orders", "Proxy", "Payments", "Inventory", "Database"],
    task: msg("Press Reduce"),
    done: minimal,
    problem: (c) =>
      c.reduceFailed || (c.reduction && !minimal(c))
        ? t("The reduction did not finish with a confirmed minimal set. Read the message on the page, then press Reduce again.")
        : null,
  },
  {
    id: "reduced",
    route: "workbench",
    view: 1,
    target: "reduced",
    title: msg("The noise is gone"),
    what: (c) => {
      const r = c.reduction;
      if (!r) return t("The smallest set of faults that still breaks the rule.");
      return t("Kept {n} of {total} faults: {ids}. It took {runs} runs, {repeats} of them repeats to confirm a result.", {
        n: r.accepted_intervention_ids.length,
        total: c.scenario?.interventions.length ?? "?",
        ids: r.accepted_intervention_ids.join(", "),
        runs: r.runs_used,
        repeats: r.confirmation_runs ?? 0,
      });
    },
    where: msg("The list of faults now marks which ones are needed and which are not."),
    why: msg("The result is 1-minimal: take away any remaining fault and the failure stops. It does not prove that no other small set exists."),
    path: ["Controller", "Browser"],
  },
  {
    id: "verify",
    route: "workbench",
    view: 2,
    target: "verify",
    title: msg("Check the opposite case"),
    what: msg("Now run the same scenario with no faults. If the rule holds, the lost answer really was what broke it."),
    where: msg("The same version, the same starting data and the same path through the services. Only the faults are switched off."),
    why: msg("One good run could be luck, so the platform repeats it three times."),
    path: ["Controller", "Orders", "Proxy", "Payments", "Inventory", "Database"],
    task: msg("Choose None active, then press Run comparison"),
    done: cleanComparison,
    problem: (c) => {
      if (!c.comparison || cleanComparison(c)) return null;
      return c.comparison.activeIds.length > 0
        ? t("That comparison still had faults switched on. Choose None active and run it again.")
        : t("Not every run passed. Look at the results on the page, then run the comparison again.");
    },
  },
  {
    id: "compared",
    route: "workbench",
    view: 2,
    target: "compared",
    title: msg("Before and after"),
    what: (c) => {
      const n = c.comparison?.runs.length ?? 0;
      return n > 0 ? t("With the faults the rule broke. Without them it held in {n} of {n} runs.", { n }) : t("The original run next to the runs without faults.");
    },
    where: msg("Both columns show the same scenario version and the same seed, so the comparison is like for like."),
    why: msg("This models a fix by removing the fault. It does not test a new build of payments; the real fix there would be an idempotency key."),
    path: ["Database", "Controller", "Browser"],
  },
  {
    id: "export",
    route: "workbench",
    view: 3,
    target: "export",
    title: msg("Take the evidence with you"),
    what: msg("Press Export JSON, then Download JSON. The file holds the scenario, the run, its events and the reduction result."),
    where: msg("From the controller's store to a file on this computer. Attach it to a bug report."),
    why: msg("A colleague gets the exact conditions of the failure instead of a description from memory."),
    path: ["Controller", "Browser"],
  },
  {
    id: "end",
    route: "workbench",
    view: 3,
    title: msg("What you have just seen"),
    what: msg("A double charge reproduced on demand, traced to one lost answer, checked without faults and ready to save as a file."),
    where: msg("All of it ran on this machine, on an isolated stand with demo services. It is not meant for production traffic."),
    why: msg("The next time this bug is suspected, the team replays a scenario instead of waiting for it to happen again."),
    path: ["Browser", "Controller", "Orders", "Proxy", "Payments", "Inventory", "Database"],
  },
];

export const textOf = (text: Text, c: GuideContext) => (typeof text === "function" ? text(c) : t(text));

export interface Size {
  width: number;
  height: number;
}

export interface Box extends Size {
  left: number;
  top: number;
}

const GAP = 16;
const EDGE = 12;

const overlap = (a: Box, b: Box) =>
  Math.max(0, Math.min(a.left + a.width, b.left + b.width) - Math.max(a.left, b.left)) *
  Math.max(0, Math.min(a.top + a.height, b.top + b.height) - Math.max(a.top, b.top));

// Puts the card beside the target: the first candidate that covers the target least wins.
// Without a target the card sits in the lower right corner.
export function placeCard(target: Box | null, card: Size, view: Size): { left: number; top: number } {
  const clamp = (x: number, size: number, room: number) => Math.max(EDGE, Math.min(x, room - size - EDGE));
  const at = (left: number, top: number) => ({ left: clamp(left, card.width, view.width), top: clamp(top, card.height, view.height) });
  const corner = at(view.width, view.height);
  if (!target) return corner;
  const candidates = [
    at(target.left + target.width + GAP, target.top),
    at(target.left - card.width - GAP, target.top),
    at(target.left, target.top + target.height + GAP),
    at(target.left, target.top - card.height - GAP),
    corner,
  ];
  let best = corner;
  let bestCover = Infinity;
  for (const p of candidates) {
    const cover = overlap({ ...p, ...card }, target);
    if (cover < bestCover) {
      best = p;
      bestCover = cover;
    }
  }
  return best;
}

// One box around every visible element of the target; null when none is on the page.
export function unionBox(rects: Box[]): Box | null {
  const shown = rects.filter((r) => r.width > 0 && r.height > 0);
  if (shown.length === 0) return null;
  const left = Math.min(...shown.map((r) => r.left));
  const top = Math.min(...shown.map((r) => r.top));
  return {
    left,
    top,
    width: Math.max(...shown.map((r) => r.left + r.width)) - left,
    height: Math.max(...shown.map((r) => r.top + r.height)) - top,
  };
}
