import { render, screen } from "@testing-library/react";
import { describe, expect, test } from "vitest";
import { AgentActionGroup } from "./AgentActionGroup";

describe("AgentActionGroup", () => {
  test("keeps confirmation actions at the end by default", () => {
    render(<AgentActionGroup aria-label="Permission actions">Allow once</AgentActionGroup>);
    expect(screen.getByLabelText("Permission actions")).toHaveClass("justify-end", "flex-wrap", "gap-2");
  });

  test("aligns contextual response actions to the start without changing their order", () => {
    render(<AgentActionGroup align="start" aria-label="Response actions"><button type="button">Review drafts</button><button type="button">Check status</button></AgentActionGroup>);
    const group = screen.getByLabelText("Response actions");
    expect(group).toHaveClass("justify-start", "flex-wrap", "gap-2");
    expect(group).not.toHaveClass("justify-end");
    expect(Array.from(group.querySelectorAll("button"), ({ textContent }) => textContent)).toEqual(["Review drafts", "Check status"]);
  });
});
