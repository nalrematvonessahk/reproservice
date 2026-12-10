import { useCallback, useEffect, useRef, useState } from "react";
import { API_BASE } from "./api";

export type Health = "checking" | "up" | "down";

const INTERVAL_MS = 15000;

// Any HTTP answer means the controller is reachable; only a network failure counts as down.
export async function checkController(signal?: AbortSignal): Promise<Health> {
  try {
    await fetch(`${API_BASE}/healthz`, { signal, cache: "no-store" });
    return "up";
  } catch {
    return signal?.aborted ? "checking" : "down";
  }
}

export function useControllerHealth(): { health: Health; retry: () => void } {
  const [health, setHealth] = useState<Health>("checking");
  const ac = useRef<AbortController | null>(null);

  const run = useCallback(async () => {
    ac.current?.abort();
    const c = new AbortController();
    ac.current = c;
    const h = await checkController(c.signal);
    if (!c.signal.aborted) setHealth(h);
  }, []);

  useEffect(() => {
    void run();
    const t = setInterval(() => void run(), INTERVAL_MS);
    return () => {
      clearInterval(t);
      ac.current?.abort();
    };
  }, [run]);

  return { health, retry: () => void run() };
}
