import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { GhostFlagsForm } from "./GhostFlagsForm";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
afterEach(cleanup);

test("keeps the risk caption link neutral while retaining the warning icon", () => {
  render(
    <GhostFlagsForm
      value={{ "skip-metadata-lock-check": "true" }}
      onChange={vi.fn()}
    />
  );
  const alert = screen.getByRole("alert");
  const link = screen.getByRole("link", {
    name: "plan.ghost.skip-metadata-lock-check-why",
  });
  expect(link).toHaveClass("text-main");
  expect(link).not.toHaveClass("text-warning");
  expect(alert.querySelector("svg")).toHaveClass("text-warning-hover");
});
