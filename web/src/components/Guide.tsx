import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Check, X } from "lucide-react";
import { GUIDE_STEPS, PLACES, placeCard, textOf, unionBox } from "../guide";
import type { Box, GuideContext } from "../guide";
import { t } from "../i18n";

interface Props {
  index: number;
  context: GuideContext;
  // False while the command palette is open: the guide steps aside but keeps its place.
  visible: boolean;
  onIndex: (index: number) => void;
  onClose: () => void;
}

const RING_PAD = 6;

const visibleTargets = (name: string | undefined) =>
  name
    ? Array.from(document.querySelectorAll<HTMLElement>(`[data-guide~="${name}"]`)).filter((e) => e.getClientRects().length > 0)
    : [];

const sameBox = (a: Box | null, b: Box | null) =>
  a === b || (!!a && !!b && a.left === b.left && a.top === b.top && a.width === b.width && a.height === b.height);

// The guided demo. It is not modal: the outlined control stays clickable, because the
// person giving the demo does every action on the real page.
export default function Guide({ index, context, visible, onIndex, onClose }: Props) {
  const step = GUIDE_STEPS[index];
  const last = index === GUIDE_STEPS.length - 1;
  const card = useRef<HTMLDivElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const [box, setBox] = useState<Box | null>(null);
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null);

  const done = step.done ? step.done(context) : true;
  const problem = step.problem?.(context) ?? null;

  // Continue only when the action finishes while its step is open: going back to a step
  // that is already done must not throw the reader forward again.
  const before = useRef({ index, done });
  useEffect(() => {
    const was = before.current;
    before.current = { index, done };
    if (step.done && was.index === index && !was.done && done) onIndex(index + 1);
  }, [index, done, step, onIndex]);

  useEffect(() => {
    heading.current?.focus({ preventScroll: true });
  }, [index]);

  // Follow the target: pages scroll, results appear and panes change size.
  useLayoutEffect(() => {
    if (!visible) return;
    let frame = 0;
    let scrolled = false;
    const tick = () => {
      const els = visibleTargets(step.target);
      if (els.length > 0 && !scrolled) {
        scrolled = true;
        const top = window.innerWidth <= 760 || els[0].offsetHeight > window.innerHeight * 0.6;
        els[0].scrollIntoView?.({ block: top ? "start" : "center" });
      }
      const next = unionBox(els.map((e) => e.getBoundingClientRect()));
      setBox((prev) => (sameBox(prev, next) ? prev : next));
      if (card.current) {
        const size = { width: card.current.offsetWidth, height: card.current.offsetHeight };
        const p = placeCard(next, size, { width: window.innerWidth, height: window.innerHeight });
        setPos((prev) => (prev && prev.left === p.left && prev.top === p.top ? prev : p));
      }
      frame = requestAnimationFrame(tick);
    };
    tick();
    return () => cancelAnimationFrame(frame);
  }, [step, visible]);

  if (!visible) return null;
  return (
    <>
      {box && (
        <div
          className="guide-ring"
          aria-hidden="true"
          style={{ left: box.left - RING_PAD, top: box.top - RING_PAD, width: box.width + RING_PAD * 2, height: box.height + RING_PAD * 2 }}
        />
      )}
      <div className="guide" role="dialog" aria-labelledby="guide-h" ref={card} style={pos ?? undefined}>
        <div className="guide-head">
          <span className="guide-count">
            {t("Step {n} of {total}", { n: index + 1, total: GUIDE_STEPS.length })}
          </span>
          <button className="icon-button" aria-label={t("End the guided demo")} onClick={onClose}>
            <X size={15} aria-hidden />
          </button>
        </div>
        <div className="guide-body">
          <h2 id="guide-h" ref={heading} tabIndex={-1}>
            {t(step.title)}
          </h2>
          <p>{textOf(step.what, context)}</p>
          <ul className="guide-path" aria-label={t("Parts of the system involved in this step")}>
            {PLACES.map((p) => {
              const on = step.path.includes(p);
              return (
                <li key={p} className={on ? "on" : undefined} aria-hidden={on ? undefined : true}>
                  {t(p)}
                </li>
              );
            })}
          </ul>
          <dl>
            <dt>{t("Where")}</dt>
            <dd>{textOf(step.where, context)}</dd>
            <dt>{t("Why")}</dt>
            <dd>{textOf(step.why, context)}</dd>
          </dl>
        </div>
        <div role="status" className="guide-status">
          {problem && <p className="guide-task problem">{problem}</p>}
          {!problem && step.task && (
            <p className={done ? "guide-task done" : "guide-task"}>
              {done && <Check size={14} aria-hidden />}
              {done ? t("Done") : t("{task}. The guide continues by itself.", { task: t(step.task) })}
            </p>
          )}
        </div>
        <div className="guide-foot">
          <button className="ghost" onClick={() => onIndex(index - 1)} disabled={index === 0}>
            {t("Back")}
          </button>
          {last && <button onClick={onClose}>{t("Finish")}</button>}
          {!last && done && <button onClick={() => onIndex(index + 1)}>{t("Next")}</button>}
        </div>
      </div>
    </>
  );
}
