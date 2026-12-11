import { useCallback, useEffect, useState } from "react";

// A tiny hash router: the UI is served as static files (nginx in the stand, Vite in dev),
// so hash routes work without server rewrites and need no extra dependency.
export type RouteName = "overview" | "scenarios" | "load" | "workbench" | "runs" | "not-found";

export const PATHS: Record<Exclude<RouteName, "not-found">, string> = {
  overview: "#/",
  scenarios: "#/scenarios",
  load: "#/scenarios/new",
  workbench: "#/run",
  runs: "#/runs",
};

export function parseHash(hash: string): RouteName {
  const path = hash.replace(/^#/, "").replace(/\/+$/, "") || "/";
  switch (path) {
    case "/":
      return "overview";
    case "/scenarios":
      return "scenarios";
    case "/scenarios/new":
      return "load";
    case "/run":
      return "workbench";
    case "/runs":
      return "runs";
    default:
      return "not-found";
  }
}

export function useRoute(): [RouteName, (to: string) => void] {
  const [route, setRoute] = useState<RouteName>(() => parseHash(window.location.hash));

  useEffect(() => {
    const onChange = () => setRoute(parseHash(window.location.hash));
    window.addEventListener("hashchange", onChange);
    return () => window.removeEventListener("hashchange", onChange);
  }, []);

  const navigate = useCallback((to: string) => {
    // Update state at once so the next render already shows the target; the hashchange
    // event that follows sets the same value.
    setRoute(parseHash(to));
    if (window.location.hash !== to) window.location.hash = to;
  }, []);

  return [route, navigate];
}
