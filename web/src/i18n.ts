// Interface languages. The English text is the key, so the source stays readable and a
// missing translation falls back to English. Translations live in locales.ts;
// i18n.test.ts fails when a used text has none.
//
// Not translated on purpose: ids, states and outcomes as the controller names them
// (ORIGINAL_FAILURE, stop_reason ...), error messages that come from the controller, and the
// exported evidence. They have to match the API and the report in every language.
import { Fragment, createElement, useSyncExternalStore } from "react";
import type { ReactNode } from "react";
import { LOCALES } from "./locales";

export type Lang = "en" | "ru" | "kk";

export const LANGS: { code: Lang; name: string }[] = [
  { code: "en", name: "English" },
  { code: "ru", name: "Русский" },
  { code: "kk", name: "Қазақша" },
];

type Params = Record<string, string | number>;

const KEY = "reproservice.lang";
const isLang = (v: unknown): v is Lang => LANGS.some((l) => l.code === v);

// The saved choice first, then the browser's languages, then English.
function initialLang(): Lang {
  try {
    const saved = window.localStorage.getItem(KEY);
    if (isLang(saved)) return saved;
    for (const l of window.navigator.languages ?? []) {
      const code = l.slice(0, 2).toLowerCase();
      if (isLang(code)) return code;
    }
  } catch {
    // no window (unit tests) or storage is blocked
  }
  return "en";
}

let lang: Lang = initialLang();
const listeners = new Set<() => void>();

function applyToDocument() {
  if (typeof document !== "undefined") document.documentElement.lang = lang;
}
applyToDocument();

export const getLang = () => lang;

export function setLang(next: Lang) {
  lang = next;
  applyToDocument();
  try {
    window.localStorage.setItem(KEY, next);
  } catch {
    // the choice still works until the page is reloaded
  }
  for (const l of listeners) l();
}

// App calls this once; its re-render carries the new language to the whole tree.
export function useLang(): Lang {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    getLang,
    getLang
  );
}

// "button|Reduce" is the text "Reduce" with a context, for words that need different
// translations in different places.
const plain = (key: string) => key.slice(key.indexOf("|") + 1);

const fill = (text: string, params?: Params) =>
  params ? text.replace(/\{(\w+)\}/g, (whole, name) => (name in params ? String(params[name]) : whole)) : text;

function lookup(key: string): string {
  if (lang === "en") return plain(key);
  const entry = LOCALES[key]?.[lang === "ru" ? 0 : 1];
  return typeof entry === "string" ? entry : plain(key);
}

export function t(key: string, params?: Params): string {
  return fill(lookup(key), params);
}

// Russian number forms: 1 запуск, 2 запуска, 5 запусков.
function russianForm(n: number): 0 | 1 | 2 {
  const ten = n % 10;
  const hundred = n % 100;
  if (ten === 1 && hundred !== 11) return 0;
  return ten >= 2 && ten <= 4 && (hundred < 12 || hundred > 14) ? 1 : 2;
}

// A text that depends on a number. The plural English form is the key in locales.ts; Russian
// may list three forms there, Kazakh keeps the noun in the singular after a number.
export function tn(n: number, one: string, other: string, params?: Params): string {
  const all = { n, ...params };
  const ru = LOCALES[other]?.[0];
  if (lang === "ru" && Array.isArray(ru)) return fill(ru[russianForm(n)], all);
  if (lang === "en") return fill(n === 1 ? one : other, all);
  return fill(lookup(other), all);
}

// Like t, for texts with elements inside: the parameters may be React nodes.
export function tx(key: string, params: Record<string, ReactNode>): ReactNode {
  const parts = lookup(key)
    .split(/(\{\w+\})/)
    .map((p) => (/^\{\w+\}$/.test(p) ? params[p.slice(1, -1)] : p));
  return createElement(Fragment, null, ...parts);
}

// Marks a text that is translated later, where it is shown: tables of labels, the guide.
export const msg = <T extends string>(key: T): T => key;
