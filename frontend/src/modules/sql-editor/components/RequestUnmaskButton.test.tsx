import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  QueryResult_MaskingRefusal_Reason as Reason,
  QueryResult_MaskingRefusalSchema,
} from "@/types/proto-es/v1/sql_service_pb";
import { RequestUnmaskButton } from "./RequestUnmaskButton";

const mocks = vi.hoisted(() => ({
  openAccessGrantDrawer: vi.fn(),
  hosted: true,
  missingPermission: false,
  drawer: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, params?: Record<string, string>) =>
      params ? `${key} ${Object.values(params).join()}` : key,
  }),
}));

vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({
    permissions,
    children,
  }: {
    permissions: string[];
    children: (props: { disabled: boolean }) => React.ReactNode;
  }) => (
    <div data-testid={permissions.join()}>
      {children({ disabled: mocks.missingPermission })}
    </div>
  ),
}));

vi.mock("@/hooks/useAppProject", () => ({
  useAppProject: (name: string) => ({ name }),
}));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  useSQLEditorEditorState: (
    selector: (state: { project: string }) => unknown
  ) => selector({ project: "projects/proj1" }),
}));

vi.mock("./AccessGrantRequestDrawer", () => ({
  AccessGrantRequestDrawer: (props: unknown) => {
    mocks.drawer(props);
    return <div data-testid="drawer" />;
  },
}));

vi.mock("./RequestDrawerHost", () => ({
  useRequestDrawerHost: () =>
    mocks.hosted
      ? { openAccessGrantDrawer: mocks.openAccessGrantDrawer }
      : null,
}));

const databases = ["instances/i/databases/app", "instances/i/databases/crm"];
const button = (reason: Reason, objects: string[]) => (
  <RequestUnmaskButton
    statement="SELECT id FROM users WHERE ssn = 'x'"
    schema="dbo"
    container=""
    refusal={create(QueryResult_MaskingRefusalSchema, {
      reason,
      objects,
      databases,
    })}
  />
);

describe("RequestUnmaskButton", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.hosted = true;
    mocks.missingPermission = false;
  });

  test.each([
    [
      Reason.MASKED_CONDITION,
      ["app.dbo.users.ssn", "app.dbo.users.tax_id"],
      "sql-editor.masking-refusal.masked-columns app.dbo.users.ssn, app.dbo.users.tax_id",
    ],
    [Reason.MASKED_CONDITION, [], "sql-editor.masking-refusal.masked-data"],
    [
      Reason.UNTRACED_COLUMNS,
      ["app.dbo.v"],
      "sql-editor.masking-refusal.untraced-objects app.dbo.v",
    ],
    [Reason.UNTRACED_COLUMNS, [], "sql-editor.masking-refusal.untraced-query"],
  ])("fills in the request for refusal %s of %j", (reason, objects, filled) => {
    render(button(reason, objects));
    fireEvent.click(
      screen.getByRole("button", { name: "sql-editor.request-unmask" })
    );
    expect(mocks.openAccessGrantDrawer).toHaveBeenCalledExactlyOnceWith({
      query: "SELECT id FROM users WHERE ssn = 'x'",
      targets: databases,
      schema: "dbo",
      container: "",
      unmask: true,
      reason: filled,
    });
  });

  test("opens its own drawer outside the SQL Editor layout", () => {
    mocks.hosted = false;
    render(button(Reason.MASKED_CONDITION, []));
    expect(screen.queryByTestId("drawer")).toBeNull();
    fireEvent.click(screen.getByRole("button"));
    expect(screen.getByTestId("drawer")).toBeInTheDocument();
    expect(mocks.drawer.mock.calls[0][0]).toMatchObject({
      targets: databases,
      unmask: true,
    });
  });

  test("is disabled for a member who cannot request access grants", () => {
    mocks.missingPermission = true;
    render(button(Reason.MASKED_CONDITION, []));
    expect(screen.getByTestId("bb.accessGrants.create")).toBeInTheDocument();
    expect(screen.getByRole("button")).toBeDisabled();
  });
});
