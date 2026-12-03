import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";
import { InstanceResourceSchema } from "@/types/proto-es/v1/instance_service_pb";
import { EnvironmentSetting_EnvironmentSchema } from "@/types/proto-es/v1/setting_service_pb";

const mocks = vi.hoisted(() => ({
  onSelectDatabase: vi.fn(),
  onBrowse: vi.fn(),
}));

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/hooks/useAppState", () => ({
  useEnvironment: () => undefined,
  usePlanFeature: () => false,
}));
vi.mock("@/stores/app", () => {
  const state = () => ({
    databasesByName: {},
    environmentList: [],
    getEnvironmentByName: () => ({
      ...create(EnvironmentSetting_EnvironmentSchema, {
        name: "environments/prod",
        id: "prod",
        title: "Production",
      }),
      color: "#4f46e5",
      order: 0,
    }),
  });
  return {
    useAppStore: Object.assign(
      (selector: (value: ReturnType<typeof state>) => unknown) => selector(state()),
      { getState: state }
    ),
  };
});

import { WelcomeDatabases } from "./WelcomeDatabases";

const database = (name: string, instance = "primary", title = instance) => create(DatabaseSchema$, {
  name: `instances/${instance}/databases/${name}`,
  project: "projects/orders",
  effectiveEnvironment: "environments/prod",
  instanceResource: create(InstanceResourceSchema, {
    name: `instances/${instance}`,
    title,
    engine: Engine.POSTGRES,
  }),
});

beforeEach(() => {
  vi.clearAllMocks();
});

describe("WelcomeDatabases", () => {
  test("shows at most five database choices in the labelled section", () => {
    const databases = ["one", "two", "three", "four", "five", "six"].map((name) => database(name));
    render(<WelcomeDatabases databases={databases} canQuery onSelectDatabase={mocks.onSelectDatabase} onBrowse={mocks.onBrowse} />);
    const region = screen.getByRole("region", { name: "common.databases" });
    expect(within(region).getAllByRole("listitem")).toHaveLength(5);
    expect(within(region).getByText("five")).toBeTruthy();
    expect(within(region).queryByText("six")).toBeNull();
    expect(mocks.onSelectDatabase).not.toHaveBeenCalled();
  });

  test("distinguishes equal database names with engine, instance and environment context", () => {
    const primary = database("orders", "primary", "Primary instance");
    const replica = database("orders", "replica", "Replica instance");
    render(<WelcomeDatabases databases={[primary, replica]} canQuery onSelectDatabase={mocks.onSelectDatabase} onBrowse={mocks.onBrowse} />);
    const primaryRow = screen.getByRole("button", { name: "instances/primary/databases/orders" });
    const replicaRow = screen.getByRole("button", { name: "instances/replica/databases/orders" });
    expect(within(primaryRow).getByText("Primary instance")).toBeTruthy();
    expect(within(replicaRow).getByText("Replica instance")).toBeTruthy();
    expect(within(primaryRow).getByText("Production")).toBeTruthy();
    expect(within(replicaRow).getByText("Production")).toBeTruthy();
    expect(primaryRow.querySelector("img")?.getAttribute("src")).toContain("postgres");
    expect(primaryRow).toHaveAttribute("title", "instances/primary/databases/orders");
  });

  test("keeps the database label separate from long instance context on narrow rows", () => {
    const instanceTitle = "Primary production database instance";
    render(<div style={{ width: 320 }}><WelcomeDatabases databases={[database("hr_prod", "primary", instanceTitle)]} canQuery onSelectDatabase={mocks.onSelectDatabase} onBrowse={mocks.onBrowse} /></div>);
    const row = screen.getByRole("button", { name: "instances/primary/databases/hr_prod" });
    const databaseLine = within(row).getByText("hr_prod").closest(".inline-flex");
    const instance = within(row).getByText(instanceTitle);
    expect(databaseLine).not.toContainElement(instance);
    expect(instance).toHaveAttribute("title", instanceTitle);
  });

  test("selects exactly the clicked database and browses without selecting a row", () => {
    const primary = database("orders");
    const replica = database("orders", "replica");
    render(<WelcomeDatabases databases={[primary, replica]} canQuery onSelectDatabase={mocks.onSelectDatabase} onBrowse={mocks.onBrowse} />);
    fireEvent.click(screen.getByRole("button", { name: "instances/replica/databases/orders" }));
    expect(mocks.onSelectDatabase).toHaveBeenCalledExactlyOnceWith(replica);
    expect(mocks.onBrowse).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "sql-editor.landing.find-database" }));
    expect(mocks.onBrowse).toHaveBeenCalledOnce();
    expect(mocks.onSelectDatabase).toHaveBeenCalledOnce();
  });

  test("keeps database context visible but prevents selection without query permission", () => {
    render(<WelcomeDatabases databases={[database("orders")]} canQuery={false} onSelectDatabase={mocks.onSelectDatabase} onBrowse={mocks.onBrowse} />);
    const row = screen.getByRole("button", { name: "instances/primary/databases/orders" });
    expect(within(row).getByText("orders")).toBeTruthy();
    expect(row).toBeDisabled();
    fireEvent.click(row);
    const browse = screen.getByRole("button", { name: "sql-editor.landing.find-database" });
    expect(browse).toBeDisabled();
    fireEvent.click(browse);
    expect(mocks.onSelectDatabase).not.toHaveBeenCalled();
    expect(mocks.onBrowse).not.toHaveBeenCalled();
  });

  test("retains the section heading and browse action when the parent supplies a discovery state", () => {
    render(<WelcomeDatabases databases={[database("orders")]} canQuery onSelectDatabase={mocks.onSelectDatabase} onBrowse={mocks.onBrowse}><p role="status">common.loading</p></WelcomeDatabases>);
    const region = screen.getByRole("region", { name: "common.databases" });
    expect(within(region).getByRole("heading", { name: "common.databases" })).toBeTruthy();
    expect(within(region).getByRole("status")).toHaveTextContent("common.loading");
    expect(within(region).queryByRole("list")).toBeNull();
    fireEvent.click(within(region).getByRole("button", { name: "sql-editor.landing.find-database" }));
    expect(mocks.onBrowse).toHaveBeenCalledOnce();
  });

  test("constrains long labels while retaining the full database resource", () => {
    const name = "orders_".repeat(40);
    const instanceTitle = "Primary instance ".repeat(20);
    const target = database(name, "primary", instanceTitle);
    render(<div style={{ width: 320 }}><WelcomeDatabases databases={[target]} canQuery onSelectDatabase={mocks.onSelectDatabase} onBrowse={mocks.onBrowse} /></div>);
    const row = screen.getByRole("button", { name: target.name });
    expect(row).toHaveAttribute("title", target.name);
    expect(row).toHaveClass("w-full", "min-w-0");
    expect(within(row).getByText(name).closest(".truncate")).not.toBeNull();
    expect(within(row).getByText(instanceTitle.trim()).closest(".truncate")).not.toBeNull();
  });
});
