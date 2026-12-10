const nodeMajor = Number(process.versions.node.split(".")[0]);
if (nodeMajor < 18 || typeof Response === "undefined") {
  throw new Error(`Web tests need Node 18 or newer (found ${process.versions.node}). Install Node 18+ and run npm ci again.`);
}

import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";

afterEach(() => {
  cleanup();
});
