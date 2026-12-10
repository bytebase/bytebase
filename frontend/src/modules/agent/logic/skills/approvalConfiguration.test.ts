// @vitest-environment node
import { expect, test } from "vitest";
import { skill } from "./approvalConfiguration";

test("refines the exact saved-rule form without replacing unrelated configuration", () => {
  expect(skill.content).toContain("omit unchanged fields");
  expect(skill.content).toContain("rule position");
  expect(skill.content).toContain("explicit native Create or Update");
  expect(skill.content).not.toContain("Saved-rule editors are review-only");
  expect(skill.content).not.toContain(
    "Saved-rule editing, deletion, replacement"
  );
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
