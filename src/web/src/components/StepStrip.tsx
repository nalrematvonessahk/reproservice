export const STEP_LABELS = ["Run", "Reduce", "Verify fix", "Export"] as const;

interface Props {
  step: number;
  available: boolean[];
  onStep: (step: number) => void;
}

export default function StepStrip({ step, available, onStep }: Props) {
  return (
    <nav aria-label="Workflow steps">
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
                {label}
              </button>
            </li>
          );
        })}
      </ol>
    </nav>
  );
}
