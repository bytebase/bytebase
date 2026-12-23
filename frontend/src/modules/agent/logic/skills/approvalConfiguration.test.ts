// @vitest-environment node
import { expect, test } from "vitest";
import { skill } from "./approvalConfiguration";

test("checks saved configuration health through the existing read-only overview", () => {
  expect(skill.description).toContain("configuration health");
  expect(skill.content).toContain("## Configuration health check (read-only)");
  expect(skill.content).toContain("policy.healthCheck");
  expect(skill.content).toContain("fresh get_approval_overview");
  expect(skill.content).toContain("No Project selection is required");
  expect(skill.content).toContain("Do not enter configuration intake");
  expect(skill.content).toContain("do not read the editor or prepare a draft");
  expect(skill.content).toContain("same source");
  expect(skill.content).toContain("exact full condition text");
  expect(skill.content).toContain("No issues found by these checks");
  expect(skill.content).toContain("unavailable or partial");
  expect(skill.content).toContain("Never change or save anything");
});

test("refines the exact saved-rule form without replacing unrelated configuration", () => {
  expect(skill.content).toContain("omit unchanged fields");
  expect(skill.content).toContain("rule position");
  expect(skill.content).toContain("explicit native Create or Update");
  expect(skill.content).not.toContain("Saved-rule editors are review-only");
  expect(skill.content).not.toContain(
    "Saved-rule editing, deletion, replacement"
  );
});

test("explains only runtime-produced new draft warnings before Open or Apply", () => {
  expect(skill.content).toContain("only new draft.healthCheck warnings");
  expect(skill.content).toContain("before Open/Apply");
  expect(skill.content).toContain("partial or unchecked coverage");
});

test("reviewer lookup uses one clarification workflow with an optional preselected form", () => {
  expect(skill.content).toContain('"Who can review?"');
  expect(skill.content).toContain("same read-only workflow");
  expect(skill.content).toContain(
    "captured flow already selects the reviewers"
  );
  expect(skill.content).toContain("Skip configuration intake");
  expect(skill.content).toContain(
    'call ask_user(kind="input", inputResourceKind="project")'
  );
  expect(skill.content).toContain("wait for the reply, not done");
  expect(skill.content).toContain(
    "closing or editing the form does not change the snapshot"
  );
  expect(skill.content).toContain("exact project ID or projects/<id>");
  expect(skill.content).toContain("bb.projects.list is not required");
  expect(skill.content).toContain("direct GetProject");
  expect(skill.content).not.toContain("Current-turn @Project is required");
});
