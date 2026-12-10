import type { ReactNode } from "react";
import { FileCode, History, LayoutDashboard, Play, RotateCcw, Search, WifiOff } from "lucide-react";
import { API_BASE } from "../api";
import type { Health } from "../health";
import { PATHS } from "../router";
import type { RouteName } from "../router";

export function LogoMark({ size = 22 }: { size?: number }) {
  const inner = Math.round(size * 0.46);
  const off = (size - inner) / 2;
  return (
    <svg className="logo" width={size} height={size} viewBox={`0 0 ${size} ${size}`} aria-hidden="true" focusable="false">
      <rect width={size} height={size} rx={size * 0.27} fill="var(--fault)" />
      <rect x={off} y={off} width={inner} height={inner} rx={2} fill="var(--bg)" />
    </svg>
  );
}

interface NavItem {
  route: RouteName;
  label: string;
  icon: ReactNode;
  disabled?: boolean;
  hint?: string;
}

function navItems(scenarioId: string | null): NavItem[] {
  return [
    { route: "overview", label: "Overview", icon: <LayoutDashboard size={16} aria-hidden /> },
    { route: "scenarios", label: "Scenarios", icon: <FileCode size={16} aria-hidden /> },
    { route: "workbench", label: "Run", icon: <Play size={16} aria-hidden />, hint: scenarioId ?? "no scenario loaded" },
    { route: "runs", label: "Runs", icon: <History size={16} aria-hidden /> },
  ];
}

function isCurrent(item: RouteName, route: RouteName) {
  return item === route || (item === "scenarios" && route === "load");
}

const HEALTH_TEXT: Record<Health, string> = {
  checking: "Checking the controller",
  up: "Controller reachable",
  down: "Controller unreachable",
};

interface SidebarProps {
  route: RouteName;
  health: Health;
  scenarioId: string | null;
  running: boolean;
  onSearch: () => void;
}

const IS_MAC = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);

export function Sidebar({ route, health, scenarioId, running, onSearch }: SidebarProps) {
  return (
    <div className="side">
      <a className="side-brand" href={PATHS.overview}>
        <LogoMark />
        <span>ReproService</span>
      </a>
      <aside className={`stand h-${health}`} aria-label="Controller address">
        <span className="stand-dot" aria-hidden="true" />
        <span className="stand-text">
          <span className="stand-label">{HEALTH_TEXT[health]}</span>
          <code>{API_BASE.replace(/^https?:\/\//, "")}</code>
        </span>
      </aside>
      <button className="side-search" onClick={onSearch} aria-keyshortcuts={IS_MAC ? "Meta+K" : "Control+K"}>
        <Search size={15} aria-hidden />
        <span className="nav-label">Search</span>
        <kbd>{IS_MAC ? "⌘K" : "Ctrl K"}</kbd>
      </button>
      <nav className="side-nav" aria-label="Main">
        <p className="side-group">Workspace</p>
        <ul>
          {navItems(scenarioId).map((it) => (
            <li key={it.route}>
              <a href={PATHS[it.route as keyof typeof PATHS]} aria-current={isCurrent(it.route, route) ? "page" : undefined}>
                {it.icon}
                <span className="nav-label">
                  {it.label}
                  {it.hint && <span className="nav-hint">{it.hint}</span>}
                </span>
                {it.route === "workbench" && running && <span className="nav-live" aria-label="running" />}
              </a>
            </li>
          ))}
        </ul>
      </nav>
      <p className="side-foot">Runs and history stay on this machine. The controller listens on 127.0.0.1 only.</p>
    </div>
  );
}

export function TabBar({ route, running }: { route: RouteName; running: boolean }) {
  return (
    <nav className="tabbar" aria-label="Sections">
      {navItems(null).map((it) => (
        <a key={it.route} href={PATHS[it.route as keyof typeof PATHS]} aria-current={isCurrent(it.route, route) ? "page" : undefined}>
          {it.icon}
          <span>{it.label}</span>
          {it.route === "workbench" && running && <span className="nav-live" aria-label="running" />}
        </a>
      ))}
    </nav>
  );
}

interface PageBarProps {
  crumbs: string[];
  sub?: string;
  children?: ReactNode;
}

// Top bar for pages other than the run workbench (which has its own TopBar with run controls).
export function PageBar({ crumbs, sub, children }: PageBarProps) {
  return (
    <header className="top">
      <h1 className="top-brand">
        <LogoMark size={20} />
        <span className="sr-only">ReproService</span>
      </h1>
      <div className="crumbs">
        {crumbs.map((c, i) => (
          <span key={c} className={i === crumbs.length - 1 ? "crumb current" : "crumb"}>
            {c}
          </span>
        ))}
        {sub && <span className="top-sub">{sub}</span>}
      </div>
      <div className="spacer" />
      {children && <div className="row top-actions">{children}</div>}
    </header>
  );
}

export function OfflineBanner({ onRetry }: { onRetry: () => void }) {
  return (
    <div className="offline" role="status">
      <WifiOff size={16} aria-hidden />
      <div>
        <strong>Cannot reach the controller at {API_BASE}</strong>
        <p>Start the stand with docker compose, or check the address. Retrying every 15 s.</p>
      </div>
      <button className="secondary" onClick={onRetry}>
        <RotateCcw size={14} aria-hidden />
        Retry now
      </button>
    </div>
  );
}
