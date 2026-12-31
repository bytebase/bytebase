import { cleanup, render, screen } from "@testing-library/react";
import { afterAll, afterEach, beforeAll, expect, test } from "vitest";
import i18n, { i18nReady } from "@/lib/i18n";
import { AccountStep } from "./AccountStep";

const initialLanguage = i18n.language;

beforeAll(async () => {
  await i18nReady;
  await i18n.changeLanguage("en-US");
});

afterEach(cleanup);
afterAll(async () => {
  await i18n.changeLanguage(initialLanguage);
});

function renderAccountStep({
  projectTitle,
  isEditMode = false,
}: {
  projectTitle?: string;
  isEditMode?: boolean;
}) {
  return render(
    <AccountStep
      isEditMode={isEditMode}
      email="automation@example.com"
      emailPrefix="automation"
      onEmailPrefixChange={() => {}}
      emailSuffix="workload.example.com"
      title=""
      onTitleChange={() => {}}
      role="GitOps Service Agent"
      onRoleChange={() => {}}
      roleEditing={false}
      onRoleEdit={() => {}}
      onRoleReset={() => {}}
      canSetRoles={true}
      projectTitle={projectTitle}
      errors={{}}
    />
  );
}

test("explains the workload account and project scope", () => {
  renderAccountStep({ projectTitle: "Example Project" });

  expect(
    screen.getByRole("heading", { name: "Bytebase account for your workload" })
  ).toBeVisible();
  expect(
    screen.getByText(
      "Your workload signs in to Bytebase with this account. The account’s roles control what the workload can do in the Example Project project."
    )
  ).toBeVisible();
});

test("explains the workload account and workspace scope in edit mode", () => {
  renderAccountStep({ isEditMode: true });

  expect(
    screen.getByRole("heading", { name: "Bytebase account for your workload" })
  ).toBeVisible();
  expect(
    screen.getByText(
      "Your workload signs in to Bytebase with this account. The account’s roles control what the workload can do in this workspace."
    )
  ).toBeVisible();
});
