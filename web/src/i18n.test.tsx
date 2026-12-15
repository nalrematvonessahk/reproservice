// @vitest-environment jsdom
import { readFileSync, readdirSync } from "node:fs";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import { getLang, setLang, t, tn } from "./i18n";
import { LOCALES } from "./locales";

const SRC = "src"; // vitest runs from web/
const STR = '"(?:[^"\\\\]|\\\\.)*"';

function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const path = `${dir}/${e.name}`;
    if (e.isDirectory()) return e.name === "generated" || e.name === "test" ? [] : sources(path);
    return /\.tsx?$/.test(e.name) && !/\.test\.|^(i18n|locales)\./.test(e.name) ? [path] : [];
  });
}

// Every text passed to t, tx, msg or tn anywhere in the source.
function usedKeys(): Set<string> {
  const keys = new Set<string>();
  for (const file of sources(SRC)) {
    const s = readFileSync(file, "utf8");
    for (const m of s.matchAll(new RegExp(`\\b(?:t|tr|tx|msg)\\(\\s*(${STR})`, "g"))) keys.add(JSON.parse(m[1]));
    for (const m of s.matchAll(new RegExp(`\\btn\\([^,]+,\\s*${STR},\\s*(${STR})`, "g"))) keys.add(JSON.parse(m[1]));
  }
  return keys;
}

const params = (s: string) => [...new Set(s.match(/\{\w+\}/g) ?? [])].sort();

afterEach(() => {
  act(() => setLang("en"));
  vi.unstubAllGlobals();
});

describe("translations", () => {
  it("cover every text the interface uses, and nothing else", () => {
    const used = usedKeys();
    expect(used.size).toBeGreaterThan(300);
    expect([...used].filter((k) => !(k in LOCALES)), "without a translation").toEqual([]);
    expect(Object.keys(LOCALES).filter((k) => !used.has(k)), "no longer used").toEqual([]);
  });

  it("keep every parameter of the English text", () => {
    for (const [key, [ru, kk]] of Object.entries(LOCALES)) {
      for (const text of [...(Array.isArray(ru) ? ru : [ru]), kk]) {
        expect(text.trim(), key).not.toBe("");
        expect(params(text), key).toEqual(params(key));
      }
    }
  });

  it("choose the form for the number", () => {
    const runs = (n: number) => tn(n, "{n} run started from this browser.", "{n} runs started from this browser.");
    expect([runs(1), runs(2)]).toEqual(["1 run started from this browser.", "2 runs started from this browser."]);
    setLang("ru");
    expect([1, 3, 5, 11, 12, 21, 22].map((n) => runs(n).split(" ").pop())).toEqual(["запуск.", "запуска.", "запусков.", "запусков.", "запусков.", "запуск.", "запуска."]);
    setLang("kk");
    expect(runs(5)).toBe("Осы браузерден 5 іске қосу басталды.");
  });

  it("separate one English word by context and fall back to English", () => {
    expect(t("step|Reduce")).toBe("Reduce");
    setLang("ru");
    expect([t("step|Reduce"), t("button|Reduce")]).toEqual(["Сокращение", "Сократить"]);
    expect(t("context|Unknown text")).toBe("Unknown text");
  });
});

describe("language switch", () => {
  it("changes the whole page at once, remembers the choice and sets the document language", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response("ok")));
    window.location.hash = "#/";
    render(<App />);
    expect(screen.getByRole("heading", { name: "Overview" })).toBeInTheDocument();

    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Interface language" }), "ru");
    expect(screen.getByRole("heading", { name: "Обзор" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Начать путеводитель" }));
    expect(screen.getByRole("dialog", { name: "Клиент платит один раз, а деньги списывают дважды" })).toBeInTheDocument();

    // Switching in the middle of the guide keeps the step.
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Язык интерфейса" }), "kk");
    expect(screen.getByRole("dialog", { name: "Клиент бір рет төлейді, ал ақша екі рет алынады" })).toBeInTheDocument();
    expect(getLang()).toBe("kk");
    expect(document.documentElement.lang).toBe("kk");
    expect(window.localStorage.getItem("reproservice.lang")).toBe("kk");
  });
});
