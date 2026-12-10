import { useEffect, useState } from "react";
import { CircleAlert, CircleCheck, Info, X } from "lucide-react";

export type ToastTone = "success" | "error" | "info";

export interface Toast {
  id: number;
  tone: ToastTone;
  title: string;
  body?: string;
}

// A module-level queue: any component can raise a toast without a provider in the tree.
let queue: Toast[] = [];
let nextId = 1;
const listeners = new Set<(items: Toast[]) => void>();
const LIFETIME_MS = 6000;
const MAX_VISIBLE = 3;

function emit() {
  for (const l of listeners) l(queue);
}

export function dismissToast(id: number) {
  queue = queue.filter((t) => t.id !== id);
  emit();
}

export function showToast(tone: ToastTone, title: string, body?: string): number {
  const id = nextId++;
  queue = [...queue, { id, tone, title, body }].slice(-MAX_VISIBLE);
  emit();
  setTimeout(() => dismissToast(id), LIFETIME_MS);
  return id;
}

export function clearToasts() {
  queue = [];
  emit();
}

const ICONS = {
  success: CircleCheck,
  error: CircleAlert,
  info: Info,
};

const WORDS: Record<ToastTone, string> = {
  success: "Done",
  error: "Error",
  info: "Note",
};

export function ToastHost() {
  const [items, setItems] = useState<Toast[]>(queue);

  useEffect(() => {
    listeners.add(setItems);
    return () => {
      listeners.delete(setItems);
    };
  }, []);

  return (
    // One polite live region that is always in the page, so screen readers announce new toasts.
    <div className="toasts" role="status" aria-live="polite">
      {items.map((t) => {
        const Icon = ICONS[t.tone];
        return (
          <div key={t.id} className={`toast t-${t.tone}`}>
            <Icon size={16} className="toast-icon" aria-hidden />
            <div className="toast-body">
              <p className="toast-title">
                <span className="sr-only">{WORDS[t.tone]}: </span>
                {t.title}
              </p>
              {t.body && <p className="toast-text">{t.body}</p>}
            </div>
            <button className="icon-button" aria-label="Dismiss notification" onClick={() => dismissToast(t.id)}>
              <X size={14} aria-hidden />
            </button>
          </div>
        );
      })}
    </div>
  );
}
