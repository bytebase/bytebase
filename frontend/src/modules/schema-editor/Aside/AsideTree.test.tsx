import { render, screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { AsideTree } from "./AsideTree";

vi.mock("../context", () => ({
  useSchemaEditorContext: () => ({ targets: [] }),
}));

vi.mock("./tree-builder", () => ({
  buildTree: () => ({
    tree: [{ key: "", label: "Invalid", isLeaf: true }],
    nodeMap: new Map(),
  }),
}));

test("a tree render error shows a framed alert without replacing schema search", () => {
  const error = vi.spyOn(console, "error").mockImplementation(() => {});
  try {
    render(<AsideTree />);
    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent("Failed to display this content.");
    expect(alert).toHaveClass("border-error/40", "bg-error/10", "text-sm");
    expect(screen.getByPlaceholderText("Search")).toBeEnabled();
  } finally {
    error.mockRestore();
  }
});
