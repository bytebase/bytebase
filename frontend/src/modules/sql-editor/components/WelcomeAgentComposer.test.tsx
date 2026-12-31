import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import { AgentEntryPoints, useToolbarEntry } from "./AgentEntryPoints";

const mocks = vi.hoisted(() => ({
  aiEnabled: true,
  isSaaS: false,
  isDev: true,
  workspace: "workspaces/current",
  selectedProject: "projects/app",
  projectContextReady: true,
  user: { name: "users/member", email: "member@example.com", workspace: "workspaces/current" },
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/utils/featureGates", () => ({
  isSaaSOrDev: (isSaaS: boolean) => isSaaS || mocks.isDev,
}));
vi.mock("@/stores/app", () => ({
  useAppStore: (selector: (state: object) => unknown) => selector({
    serverInfo: { aiEnabled: mocks.aiEnabled },
    currentUser: mocks.user,
    isSaaSMode: () => mocks.isSaaS,
    workspaceResourceName: () => mocks.workspace,
  }),
}));
vi.mock("../store/editor", () => ({
  useSQLEditorEditorState: (selector: (state: object) => unknown) => selector({
    project: mocks.selectedProject,
    projectContextReady: mocks.projectContextReady,
  }),
}));
vi.mock("@/modules/agent/components/LandingAgentComposer", () => ({
  LandingAgentComposer: ({ contextName, contextTitle, workspaceName, placeholder, compact, sqlEditor, starterIds }: {
    contextName: string; contextTitle: string; workspaceName: string; placeholder: string;
    compact?: boolean; sqlEditor?: boolean; starterIds?: string[];
  }) => {
    const [draft, setDraft] = useState("");
    return <form aria-label="Landing handoff" data-context={contextName} data-workspace={workspaceName} data-compact={compact} data-sql-editor={sqlEditor} data-starters={starterIds?.join(",")}>
      <label>{contextTitle}<input aria-label={placeholder} value={draft} onChange={(event) => setDraft(event.target.value)} /></label>
    </form>;
  },
}));

import { WelcomeAgentComposer } from "./WelcomeAgentComposer";

const project = create(ProjectSchema, { name: "projects/app", title: "Application" });

function FallbackEntry() {
  return useToolbarEntry(true) ? <button type="button">Fallback Agent</button> : null;
}

function NativeEntry() {
  useToolbarEntry(false);
  return <button type="button">Editor Agent</button>;
}

const view = (selectedProject = project) => <AgentEntryPoints>
  <FallbackEntry />
  <WelcomeAgentComposer project={selectedProject} />
</AgentEntryPoints>;

beforeEach(() => {
  mocks.aiEnabled = true;
  mocks.isSaaS = false;
  mocks.isDev = true;
  mocks.workspace = "workspaces/current";
  mocks.selectedProject = project.name;
  mocks.projectContextReady = true;
  mocks.user = { name: "users/member", email: "member@example.com", workspace: mocks.workspace };
});
afterEach(cleanup);

describe("WelcomeAgentComposer", () => {
  test("uses Workspace scope while a Project session remains parked and pending", () => {
    mocks.selectedProject = "projects/retained";
    mocks.projectContextReady = false;
    render(<AgentEntryPoints><WelcomeAgentComposer workspaceLanding workspaceTitle="Current Workspace" /></AgentEntryPoints>);
    const composer = screen.getByRole("form", { name: "Landing handoff" });
    expect(composer).toHaveAttribute("data-context", mocks.workspace);
    expect(screen.getByRole("heading", { name: "sql-editor.landing.task-heading" })).toBeVisible();
    expect(composer).toHaveTextContent("Current Workspace");
    expect(composer).not.toHaveTextContent("Application");
  });
  test("provides the compact SQL handoff with project context instead of the fallback icon", () => {
    render(view());
    const composer = screen.getByRole("form", { name: "Landing handoff" });
    expect(screen.queryByText("sql-editor.landing.task-heading")).toBeNull();
    expect(composer).toHaveAttribute("data-context", project.name);
    expect(composer).toHaveAttribute("data-workspace", mocks.workspace);
    expect(composer).toHaveAttribute("data-compact", "true");
    expect(composer).toHaveAttribute("data-sql-editor", "true");
    expect(composer).not.toHaveAttribute("data-starters");
    expect(screen.getByRole("textbox", { name: "agent.contextual-start.sql-heading" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Fallback Agent" })).toBeNull();
  });

  test.each(["no project", "AI unavailable", "production self-hosted", "wrong workspace"])("preserves the fallback for %s", (state) => {
    if (state === "AI unavailable") mocks.aiEnabled = false;
    if (state === "production self-hosted") mocks.isDev = false;
    if (state === "wrong workspace") mocks.user = { ...mocks.user, workspace: "workspaces/other" };
    render(<AgentEntryPoints><FallbackEntry /><WelcomeAgentComposer project={state === "no project" ? undefined : project} /></AgentEntryPoints>);
    expect(screen.queryByRole("form")).toBeNull();
    expect(screen.getByRole("button", { name: "Fallback Agent" })).toBeVisible();
  });

  test("supports enabled SaaS deployments without dev mode", () => {
    mocks.isDev = false;
    mocks.isSaaS = true;
    render(view());
    expect(screen.getByRole("form", { name: "Landing handoff" })).toBeVisible();
  });

  test("provides the compact SQL handoff in verified Workspace scope", () => {
    mocks.selectedProject = "";
    render(<AgentEntryPoints><FallbackEntry /><WelcomeAgentComposer workspaceTitle="Current Workspace" /></AgentEntryPoints>);
    const composer = screen.getByRole("form", { name: "Landing handoff" });
    expect(composer).toHaveAttribute("data-context", mocks.workspace);
    expect(composer).toHaveAttribute("data-workspace", mocks.workspace);
    expect(composer).toHaveAttribute("data-compact", "true");
    expect(composer).toHaveAttribute("data-sql-editor", "true");
    expect(composer).toHaveTextContent("Current Workspace");
    expect(screen.getByRole("textbox", { name: "agent.contextual-start.sql-heading" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Fallback Agent" })).toBeNull();
  });

  test.each(["unresolved", "pending", "mismatched", "stale project"])("preserves fallback for %s SQL scope", (state) => {
    if (state === "pending") {
      mocks.selectedProject = "";
      mocks.projectContextReady = false;
    }
    if (state === "mismatched") mocks.selectedProject = "projects/another";
    if (state === "stale project") mocks.selectedProject = "";
    render(<AgentEntryPoints><FallbackEntry /><WelcomeAgentComposer project={state === "unresolved" || state === "pending" ? undefined : project} workspaceTitle="Current Workspace" /></AgentEntryPoints>);
    expect(screen.queryByRole("form")).toBeNull();
    expect(screen.getByRole("button", { name: "Fallback Agent" })).toBeVisible();
  });

  test("restores fallback registration after the composer disappears", () => {
    const { rerender } = render(view());
    expect(screen.queryByRole("button", { name: "Fallback Agent" })).toBeNull();
    mocks.aiEnabled = false;
    rerender(view());
    expect(screen.getByRole("button", { name: "Fallback Agent" })).toBeVisible();
  });

  test("keeps the native editor entry usable when leaving the landing", () => {
    const { rerender } = render(view());
    rerender(<AgentEntryPoints><FallbackEntry /><NativeEntry /></AgentEntryPoints>);
    expect(screen.queryByRole("form")).toBeNull();
    expect(screen.queryByRole("button", { name: "Fallback Agent" })).toBeNull();
    expect(screen.getByRole("button", { name: "Editor Agent" })).toBeVisible();
  });

  test.each(["project", "user", "workspace"])("does not carry a local prompt across %s changes", (change) => {
    const { rerender } = render(view());
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "Private draft" } });
    if (change === "user") mocks.user = { ...mocks.user, name: "users/another", email: "another@example.com" };
    if (change === "workspace") {
      mocks.workspace = "workspaces/another";
      mocks.user = { ...mocks.user, workspace: mocks.workspace };
    }
    if (change === "project") mocks.selectedProject = "projects/another";
    rerender(view(change === "project" ? create(ProjectSchema, { name: "projects/another", title: "Another" }) : project));
    expect(screen.getByRole("textbox")).toHaveValue("");
  });

  test("does not carry a local prompt between Project and Workspace scope", () => {
    const { rerender } = render(view());
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "Project draft" } });
    mocks.selectedProject = "";
    rerender(<AgentEntryPoints><FallbackEntry /><WelcomeAgentComposer workspaceTitle="Current Workspace" /></AgentEntryPoints>);
    expect(screen.getByRole("textbox")).toHaveValue("");
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "Workspace draft" } });
    mocks.selectedProject = project.name;
    rerender(view());
    expect(screen.getByRole("textbox")).toHaveValue("");
  });
});
