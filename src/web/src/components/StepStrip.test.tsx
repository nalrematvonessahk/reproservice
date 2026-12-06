// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import StepStrip from "./StepStrip";

describe("<StepStrip/>", () => {
  it("marks the current step and disables unavailable steps", () => {
    render(<StepStrip step={1} available={[true, true, false, false]} onStep={() => {}} />);
    expect(screen.getByRole("button", { name: /Reduce/ })).toHaveAttribute("aria-current", "step");
    expect(screen.getByRole("button", { name: /Verify fix/ })).toBeDisabled();
    expect(screen.getByRole("button", { name: /Run$/ })).toBeEnabled();
  });

  it("reports the chosen step index", async () => {
    const onStep = vi.fn();
    render(<StepStrip step={0} available={[true, true, true, true]} onStep={onStep} />);
    await userEvent.click(screen.getByRole("button", { name: /Export/ }));
    expect(onStep).toHaveBeenCalledWith(3);
  });
});
