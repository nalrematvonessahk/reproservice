import { msg, t } from "../i18n";
export const STEP_LABELS = [msg("Run"), msg("step|Reduce"), msg("Verify fix"), msg("Export")] as const;

interface Props {
  step: number;
  available: boolean[];
  onStep: (step: number) => void;
}

export default function StepStrip({ step, available, onStep }: Props) {
  return (
    <nav aria-label={t("Workflow steps")}>
      <ol className="steps">
        {STEP_LABELS.map((label, i) => {
          const state = i === step ? "current" : available[i] && i < step ? "done" : "";
          return (
            <li key={label} className={state}>
              <button
                onClick={() => onStep(i)}
                disabled={!available[i]}
                aria-current={i === step ? "step" : undefined}
              >
                <span className="n" aria-hidden="true">
                  {i + 1}
                </span>
                {t(label)}
              </button>
            </li>
          );
        })}
      </ol>
    </nav>
  );
}
