// @vitest-environment jsdom
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import EnvironmentMismatch from "./EnvironmentMismatch";
import type { ErrorView } from "../api";

const error: ErrorView = {
  code: "ENVIRONMENT_MISMATCH",
  message: "The scenario was recorded in a different environment.",
  correlation_id: "corr-7",
  mismatches: [
    { field: "seed_hash", pinned: "sha256:aaa", actual: "sha256:bbb" },
    { field: "image_digests.orders", pinned: "sha256:old", actual: "" },
    { field: "checkout_timeout_ms", pinned: "5000", actual: "15000" },
  ],
};

describe("<EnvironmentMismatch/>", () => {
  it("announces the error and lists every differing field with both values", () => {
    render(<EnvironmentMismatch error={error} />);
    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent("ENVIRONMENT_MISMATCH");
    const rows = within(screen.getByRole("table")).getAllByRole("row");
    expect(rows).toHaveLength(4);
    expect(within(rows[1]).getByText("Seed hash")).toBeInTheDocument();
    expect(within(rows[1]).getByText("sha256:aaa")).toBeInTheDocument();
    expect(within(rows[1]).getByText("sha256:bbb")).toBeInTheDocument();
    expect(within(rows[2]).getByText("Image digest: orders")).toBeInTheDocument();
    expect(within(rows[2]).getByText("(not set)")).toBeInTheDocument();
    expect(within(rows[3]).getByText("Checkout timeout (ms)")).toBeInTheDocument();
    expect(screen.getByText("correlation_id: corr-7")).toBeInTheDocument();
  });

  it("offers the import for this stand and calls back", async () => {
    const onRepin = vi.fn();
    render(<EnvironmentMismatch error={error} onRepin={onRepin} />);
    await userEvent.click(screen.getByRole("button", { name: "Import for this stand" }));
    expect(onRepin).toHaveBeenCalledTimes(1);
  });

  it("disables the button while importing", () => {
    render(<EnvironmentMismatch error={error} onRepin={vi.fn()} repinBusy />);
    expect(screen.getByRole("button", { name: "Importing..." })).toBeDisabled();
  });

  it("has no button without a handler and no table without mismatches", () => {
    render(<EnvironmentMismatch error={{ ...error, mismatches: undefined }} />);
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.queryByRole("table")).toBeNull();
  });
});
