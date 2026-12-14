import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import { AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { NeonWarning } from "./NeonWarning";

afterEach(cleanup);

test("keeps evidence before the shared action footer", () => {
  render(
    <NeonWarning
      title="Neon did not respond"
      description="Try again in a moment."
      actions={
        <AlertActions>
          <Button size="sm" appearance="outline">
            Try again
          </Button>
        </AlertActions>
      }
    >
      <p>Discovery is incomplete.</p>
    </NeonWarning>
  );
  const alert = screen.getByRole("alert");
  expect(alert).toHaveClass("text-main");
  expect(alert).not.toHaveClass("text-warning-hover");
  const retry = screen.getByRole("button", { name: "Try again" });
  const footer = retry.closest('[data-slot="alert-footer"]');
  expect(alert).toHaveTextContent("Neon did not respond");
  expect(alert).toHaveTextContent("Try again in a moment.");
  expect(alert).toContainElement(footer as HTMLElement);
  expect(footer?.parentElement?.lastElementChild).toBe(footer);
  expect(footer?.previousElementSibling).toHaveTextContent(
    "Discovery is incomplete."
  );
});
