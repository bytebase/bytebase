import { create } from "@bufbuild/protobuf";
import { type ReactElement, useState } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  lazyExtractDomRefSuggestions,
  lazyExtractDomTree,
} from "@/modules/agent/dom";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  DataSource_AWSCredentialSchema,
  DataSource_AuthenticationType,
  DataSource_CloudSQLIPType,
  DataSource_GCPCredentialSchema,
  DataSourceSchema,
} from "@/types/proto-es/v1/instance_service_pb";
import { FormField, ResponsiveFormLayout } from "../ui/form";
import {
  CredentialSourceForm,
  offeredCloudSQLIPTypes,
  showsCloudSQLIPType,
} from "./CredentialSourceForm";
import type { EditDataSource } from "./common";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

vi.mock("react-i18next", () => ({
  Trans: ({ i18nKey }: { i18nKey: string }) => <>{i18nKey}</>,
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

const serverState = vi.hoisted(() => ({ isSaaSMode: false }));

vi.mock("@/hooks/useAppState", () => ({
  useServerState: () => ({
    isSaaSMode: serverState.isSaaSMode,
  }),
}));

const makeDataSource = (
  authenticationType: DataSource_AuthenticationType
): EditDataSource => ({
  ...create(DataSourceSchema, {
    id: "admin",
    authenticationType,
  }),
  pendingCreate: false,
  updatedPassword: "",
  updatedMasterPassword: "",
  updatedToken: "",
});

function render(element: ReactElement) {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);

  act(() => {
    root.render(element);
  });

  return {
    container,
    unmount: () => {
      act(() => {
        root.unmount();
      });
      container.remove();
    },
  };
}

describe("CredentialSourceForm", () => {
  beforeEach(() => {
    serverState.isSaaSMode = false;
  });

  test.each([
    [
      DataSource_AuthenticationType.AZURE_IAM,
      "instance.iam-extension.default-credential.azure",
    ],
    [
      DataSource_AuthenticationType.AWS_RDS_IAM,
      "instance.iam-extension.default-credential.aws",
    ],
    [
      DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM,
      "instance.iam-extension.default-credential.gcp",
    ],
  ])(
    "renders default credential help through i18n for authentication type %s",
    (authenticationType, expectedKey) => {
      const { container, unmount } = render(
        <CredentialSourceForm
          dataSource={makeDataSource(authenticationType)}
          engine={Engine.POSTGRES}
          allowEdit={true}
          onDataSourceChange={vi.fn()}
        />
      );

      expect(container.textContent).toContain(expectedKey);

      unmount();
    }
  );

  test("hides AWS IAM credentials from Agent DOM snapshots", async () => {
    const dataSource = makeDataSource(
      DataSource_AuthenticationType.AWS_RDS_IAM
    );
    dataSource.iamExtension = {
      case: "awsCredential",
      value: create(DataSource_AWSCredentialSchema, {
        accessKeyId: "AKIAEXAMPLEKEY",
        secretAccessKey: "example-secret-access-key",
        sessionToken: "example-session-token",
        roleArn: "arn:aws:iam::123456789012:role/example",
      }),
    };
    const { unmount } = render(
      <CredentialSourceForm
        dataSource={dataSource}
        engine={Engine.POSTGRES}
        allowEdit={true}
        onDataSourceChange={vi.fn()}
      />
    );

    const { tree } = await lazyExtractDomTree();
    const suggestions = await lazyExtractDomRefSuggestions();

    expect(tree).not.toContain("AKIAEXAMPLEKEY");
    expect(tree).not.toContain("example-secret-access-key");
    expect(tree).not.toContain("example-session-token");
    expect(tree).toContain("arn:aws:iam::123456789012:role/example");
    expect(suggestions.map(({ value }) => value)).not.toContain(
      "AKIAEXAMPLEKEY"
    );
    expect(suggestions.map(({ value }) => value)).not.toContain(
      "example-secret-access-key"
    );
    expect(suggestions.map(({ value }) => value)).not.toContain(
      "example-session-token"
    );
    expect(
      suggestions.filter(({ label }) =>
        ["Access Key ID", "Secret Access Key", "Session Token"].includes(
          label
        )
      )
    ).toEqual([]);

    unmount();
  });

  test.each([true, false])(
    "GCP credential respects allowEdit=%s for typing and drops",
    (allowEdit) => {
      serverState.isSaaSMode = true;
      const dataSource = makeDataSource(
        DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM
      );
      dataSource.pendingCreate = true;
      dataSource.iamExtension = {
        case: "gcpCredential",
        value: create(DataSource_GCPCredentialSchema),
      };
      const onDataSourceChange = vi.fn();
      const { container, unmount } = render(
        <CredentialSourceForm
          dataSource={dataSource}
          engine={Engine.POSTGRES}
          allowEdit={allowEdit}
          onDataSourceChange={onDataSourceChange}
        />
      );
      const field = container.querySelector("textarea")!;
      expect(field.disabled).toBe(!allowEdit);
      expect(field.required).toBe(allowEdit);
      expect(field.labels?.[0]?.textContent).toContain(
        "instance.iam-extension.specific-credential"
      );
      expect(
        document.getElementById(field.getAttribute("aria-describedby")!)
          ?.textContent
      ).toBe("instance.create-gcp-credentials common.detailed-guide");
      act(() => {
        Object.getOwnPropertyDescriptor(
          HTMLTextAreaElement.prototype,
          "value"
        )!.set!.call(field, "{}");
        field.dispatchEvent(new Event("input", { bubbles: true }));
      });
      expect(onDataSourceChange).toHaveBeenCalledTimes(allowEdit ? 1 : 0);
      if (!allowEdit) {
        const read = vi
          .spyOn(FileReader.prototype, "readAsText")
          .mockImplementation(() => {});
        try {
          const drop = new Event("drop", { bubbles: true, cancelable: true });
          Object.assign(drop, {
            dataTransfer: { files: [new File(["{}"], "credential.json")] },
          });
          act(() => {
            field.dispatchEvent(drop);
          });
          expect(read).not.toHaveBeenCalled();
        } finally {
          read.mockRestore();
        }
      }
      unmount();
    }
  );

  test("hides GCP IAM credential contents from Agent DOM snapshots", async () => {
    const dataSource = makeDataSource(
      DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM
    );
    dataSource.iamExtension = {
      case: "gcpCredential",
      value: create(DataSource_GCPCredentialSchema, {
        content: '{"private_key":"example-gcp-private-key"}',
      }),
    };
    const { unmount } = render(
      <CredentialSourceForm
        dataSource={dataSource}
        engine={Engine.POSTGRES}
        allowEdit={true}
        onDataSourceChange={vi.fn()}
      />
    );

    const { tree } = await lazyExtractDomTree();
    const suggestions = await lazyExtractDomRefSuggestions();

    expect(tree).not.toContain("example-gcp-private-key");
    expect(suggestions.map(({ value }) => value)).not.toContain(
      '{"private_key":"example-gcp-private-key"}'
    );
    expect(suggestions.some(({ tag }) => tag === "textarea")).toBe(false);

    unmount();
  });

  test("keeps default credential help below the title in a compact dependent group", () => {
    const { container, unmount } = render(
      <ResponsiveFormLayout layout="horizontal">
        <FormField title="Authentication">
          <ResponsiveFormLayout layout="inherit" density="compact">
            <CredentialSourceForm
              dataSource={makeDataSource(
                DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM
              )}
              engine={Engine.POSTGRES}
              allowEdit={true}
              onDataSourceChange={vi.fn()}
            />
          </ResponsiveFormLayout>
        </FormField>
      </ResponsiveFormLayout>
    );

    const credentialSource = container.querySelectorAll(
      '[data-slot="form-field"]'
    )[1];
    const description = credentialSource?.querySelector(
      '[data-slot="form-field-description"]'
    );

    expect(
      credentialSource?.querySelector('[data-slot="form-field-control"]')
    ).toBeNull();
    expect(
      credentialSource?.querySelector('[data-slot="form-field-header"]')
        ?.lastElementChild
    ).toBe(description);

    unmount();
  });

  test("shows the Cloud SQL IP selector only for Cloud SQL MySQL/Postgres IAM", () => {
    const { GOOGLE_CLOUD_SQL_IAM, PASSWORD } = DataSource_AuthenticationType;
    expect(showsCloudSQLIPType(Engine.MYSQL, GOOGLE_CLOUD_SQL_IAM)).toBe(true);
    expect(showsCloudSQLIPType(Engine.POSTGRES, GOOGLE_CLOUD_SQL_IAM)).toBe(
      true
    );
    // Spanner/BigQuery reuse the Google IAM auth type but do not use cloudsqlconn.
    expect(showsCloudSQLIPType(Engine.SPANNER, GOOGLE_CLOUD_SQL_IAM)).toBe(
      false
    );
    expect(showsCloudSQLIPType(Engine.BIGQUERY, GOOGLE_CLOUD_SQL_IAM)).toBe(
      false
    );
    expect(showsCloudSQLIPType(Engine.POSTGRES, PASSWORD)).toBe(false);
  });

  test("renders the selector for Postgres GCP IAM but not for Spanner", () => {
    const shown = render(
      <CredentialSourceForm
        dataSource={makeDataSource(
          DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM
        )}
        engine={Engine.POSTGRES}
        allowEdit={true}
        onDataSourceChange={vi.fn()}
      />
    );
    expect(shown.container.textContent).toContain(
      "instance.cloud-sql-ip-type.label"
    );
    shown.unmount();

    const spanner = render(
      <CredentialSourceForm
        dataSource={makeDataSource(
          DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM
        )}
        engine={Engine.SPANNER}
        allowEdit={true}
        onDataSourceChange={vi.fn()}
      />
    );
    expect(spanner.container.textContent).not.toContain(
      "instance.cloud-sql-ip-type.label"
    );
    spanner.unmount();
  });

  test("offers Public and Private only, grandfathering an existing PSC value", () => {
    const { PUBLIC, PRIVATE, PSC, CLOUD_SQL_IP_TYPE_UNSPECIFIED } =
      DataSource_CloudSQLIPType;
    expect(offeredCloudSQLIPTypes(CLOUD_SQL_IP_TYPE_UNSPECIFIED)).toEqual([
      PUBLIC,
      PRIVATE,
    ]);
    expect(offeredCloudSQLIPTypes(PRIVATE)).toEqual([PUBLIC, PRIVATE]);
    expect(offeredCloudSQLIPTypes(PSC)).toEqual([PUBLIC, PRIVATE, PSC]);
  });

  test("keeps the specific credential source selected after changing from default", () => {
    function StatefulCredentialSourceForm() {
      const [dataSource, setDataSource] = useState<EditDataSource>(() =>
        makeDataSource(DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM)
      );
      return (
        <CredentialSourceForm
          dataSource={dataSource}
          engine={Engine.POSTGRES}
          allowEdit={true}
          onDataSourceChange={(updates) =>
            setDataSource((prev) => ({ ...prev, ...updates }))
          }
        />
      );
    }

    const { container, unmount } = render(<StatefulCredentialSourceForm />);

    const specificCredential = container.querySelector(
      '[role="switch"]'
    ) as HTMLElement;
    act(() => {
      specificCredential.click();
    });

    expect(specificCredential.getAttribute("aria-checked")).toBe("true");
    expect(
      container.querySelector("textarea")?.getAttribute("placeholder")
    ).toBe("instance.type-or-paste-credentials-write-only");
    expect(
      container.querySelector("textarea")
        ?.closest('[data-slot="form-field"]')
        ?.querySelector('[data-slot="form-field-description"]')?.textContent
    ).toContain("instance.create-gcp-credentials");

    unmount();
  });

  test.each([
    ["Access Key ID", ""],
    ["instance.role-arn", "arn:aws:iam::123456789012:role/example"],
  ])("DynamoDB on Cloud targets %s rather than the locked source", (label, roleArn) => {
    serverState.isSaaSMode = true;
    const dataSource = makeDataSource(DataSource_AuthenticationType.AWS_RDS_IAM);
    dataSource.pendingCreate = true;
    dataSource.iamExtension = {
      case: "awsCredential",
      value: create(DataSource_AWSCredentialSchema, { roleArn }),
    };
    const { container, unmount } = render(
      <CredentialSourceForm
        dataSource={dataSource}
        engine={Engine.DYNAMODB}
        allowEdit
        onDataSourceChange={vi.fn()}
      />
    );
    try {
      expect(container.querySelector('[role="switch"]')).toHaveAttribute("aria-disabled", "true");
      expect(container.querySelector("[data-connection-default-credentials]")).toBeNull();
      const target = container.querySelector("[data-connection-auth]");
      expect(target).toBeEnabled();
      expect(target).toHaveAttribute("aria-label", label);
    } finally {
      unmount();
    }
  });

  test("keeps the SaaS-forced specific credential source stable", () => {
    serverState.isSaaSMode = true;

    function StatefulCredentialSourceForm() {
      const [dataSource, setDataSource] = useState<EditDataSource>(() =>
        makeDataSource(DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM)
      );
      return (
        <CredentialSourceForm
          dataSource={dataSource}
          engine={Engine.POSTGRES}
          allowEdit={true}
          onDataSourceChange={(updates) =>
            setDataSource((prev) => ({ ...prev, ...updates }))
          }
        />
      );
    }

    const { container, unmount } = render(<StatefulCredentialSourceForm />);

    const specificCredential = container.querySelector(
      '[role="switch"]'
    ) as HTMLElement;

    expect(specificCredential.getAttribute("aria-checked")).toBe("true");
    expect(specificCredential).toHaveAttribute("aria-disabled", "true");
    expect(
      container.querySelector("textarea")?.getAttribute("placeholder")
    ).toBe("instance.type-or-paste-credentials-write-only");

    unmount();
  });

  test("does not rewrite a credential that is already specific", () => {
    const onDataSourceChange = vi.fn();
    const dataSource = makeDataSource(
      DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM
    );
    dataSource.iamExtension = {
      case: "gcpCredential",
      value: create(DataSource_GCPCredentialSchema, {
        content: "{}",
      }),
    };

    const { container, unmount } = render(
      <CredentialSourceForm
        dataSource={dataSource}
        engine={Engine.POSTGRES}
        allowEdit={true}
        onDataSourceChange={onDataSourceChange}
      />
    );

    const specificCredential = container.querySelector(
      '[role="switch"]'
    ) as HTMLElement;

    expect(specificCredential.getAttribute("aria-checked")).toBe("true");
    expect(onDataSourceChange).not.toHaveBeenCalled();

    unmount();
  });
});
