import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { WorkflowTypeField } from "./WorkflowTypeField";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
  Trans: ({ i18nKey }: { i18nKey: string }) => i18nKey,
}));

afterEach(cleanup);

test("keeps the limitations reference below the evidence with standard spacing", () => {
  render(<WorkflowTypeField value="state" onChange={vi.fn()} />);

  const link = screen.getByRole("link", {
    name: "gitops.setup.workflow-type.limits-link",
  });
  const actions = link.closest('[data-slot="alert-actions"]');
  expect(actions).toHaveClass("mt-3", "gap-2", "justify-start", "flex-wrap");
  expect(actions?.parentElement).toHaveAttribute("data-slot", "alert-footer");
  expect(actions).not.toContainElement(screen.getByRole("list"));
  expect(link).toHaveClass("h-auto", "min-h-7", "px-2", "text-xs", "leading-4", "gap-1.5", "bg-background", "text-control", "border-control-border", "whitespace-normal", "wrap-anywhere");
  expect(link.querySelector("svg")).toHaveClass("size-3.5");
  expect(link).toHaveAttribute("target", "_blank");
  expect(link).toHaveAttribute(
    "href",
    "https://docs.bytebase.com/gitops/state-based-workflow/limitations?source=console"
  );
});

test("omits state-based limitations for migration-based workflows", () => {
  render(<WorkflowTypeField value="migration" onChange={vi.fn()} />);
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.queryByRole("link", { name: "gitops.setup.workflow-type.limits-link" })).toBeNull();
});
