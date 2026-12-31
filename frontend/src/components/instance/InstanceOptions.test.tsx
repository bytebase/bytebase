import { create } from "@bufbuild/protobuf";
import { render, screen } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  DataSource_AuthenticationType,
  DataSourceType,
  SyncDatabasesSchema,
} from "@/types/proto-es/v1/instance_service_pb";
import { InstanceOptions } from "./InstanceOptions";

const mocks = vi.hoisted(() => ({
  context: {} as Record<string, unknown>,
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("./InstanceFormContext", () => ({
  useInstanceFormContext: () => mocks.context,
}));

function setupContext(syncDatabases?: ReturnType<typeof create<typeof SyncDatabasesSchema>>) {
  mocks.context = {
    isCreating: true,
    basicInfo: {
      engine: Engine.POSTGRES,
      syncDatabases,
    },
    editingDataSource: {
      type: DataSourceType.ADMIN,
      authenticationType: DataSource_AuthenticationType.PASSWORD,
      database: "",
      sshEnabled: false,
      extraConnectionParameters: {},
    },
    specs: {
      showSSH: true,
      showDatabase: true,
      hasExtraParameters: true,
    },
    labelKVList: [],
    hideAdvancedFeatures: false,
  };
}

describe("InstanceOptions", () => {
  test("shows All when syncDatabases is undefined", () => {
    setupContext(undefined);
    render(<InstanceOptions>child</InstanceOptions>);
    const summary = screen.getByText("instance.options.title").closest("summary");
    expect(summary?.textContent).toContain("instance.sync-databases.selfcommon.all");
  });

  test("shows None when syncDatabases is present with an empty allowlist", () => {
    setupContext(create(SyncDatabasesSchema, { databases: [] }));
    render(<InstanceOptions>child</InstanceOptions>);
    const summary = screen.getByText("instance.options.title").closest("summary");
    expect(summary?.textContent).toContain("instance.sync-databases.selfinstance.options.none");
    expect(summary?.textContent).not.toContain("common.all");
  });

  test("shows the selected count when syncDatabases has entries", () => {
    setupContext(create(SyncDatabasesSchema, { databases: ["orders", "billing"] }));
    render(<InstanceOptions>child</InstanceOptions>);
    const summary = screen.getByText("instance.options.title").closest("summary");
    expect(summary?.textContent).toContain("instance.sync-databases.self2");
  });
});
