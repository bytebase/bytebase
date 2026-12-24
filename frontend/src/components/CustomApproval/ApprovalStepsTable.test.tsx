import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { Button } from "@/components/ui/button";
import { PresetRoleType } from "@/types";
import { ApprovalStepsTable } from "./ApprovalStepsTable";

afterEach(cleanup);

vi.mock("@/components/RoleSelect", () => ({ RoleSelect: () => null }));

test("names each step action and keeps the boundary moves disabled", () => {
  const change = vi.fn();
  render(<ApprovalStepsTable roles={["first","second"]} editable allowAdmin onRolesChange={change} />);
  const button = (name: string) => screen.getByRole("button", { name });
  expect(button("Move step 1 up")).toBeDisabled();
  expect(button("Move step 2 down")).toBeDisabled();
  fireEvent.click(button("Move step 2 up"));
  expect(change).toHaveBeenLastCalledWith(["second", "first"]);
  fireEvent.click(button("Delete step 1"));
  expect(change).toHaveBeenLastCalledWith(["second"]);
});

test("places additional actions beside Add node in one wrapping command row", () => {
  const onRolesChange = vi.fn();
  render(
    <ApprovalStepsTable
      roles={[]}
      editable
      allowAdmin
      onRolesChange={onRolesChange}
      actions={<Button appearance="outline">Who can review?</Button>}
    />
  );
  const add = screen.getByRole("button", { name: "Add node" });
  const preview = screen.getByRole("button", { name: "Who can review?" });
  expect(add.parentElement).toBe(preview.parentElement);
  expect(add.parentElement).toHaveClass("flex", "flex-wrap", "gap-2");
  fireEvent.click(add);
  expect(onRolesChange).toHaveBeenCalledWith([PresetRoleType.WORKSPACE_ADMIN]);
});

test("keeps additional actions available in a read-only table", () => {
  render(
    <ApprovalStepsTable
      roles={[]}
      editable={false}
      allowAdmin={false}
      onRolesChange={vi.fn()}
      actions={<Button appearance="outline">Who can review?</Button>}
    />
  );
  expect(screen.queryByRole("button", { name: "Add node" })).toBeNull();
  expect(screen.getByRole("button", { name: "Who can review?" })).toBeEnabled();
});

test("does not render an empty command row for a read-only table", () => {
  const { container } = render(
    <ApprovalStepsTable
      roles={[]}
      editable={false}
      allowAdmin={false}
      onRolesChange={vi.fn()}
    />
  );
  expect(container.querySelector(".mt-4")).toBeNull();
});
