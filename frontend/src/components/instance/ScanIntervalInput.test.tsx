import { create } from "@bufbuild/protobuf";
import { type Duration, DurationSchema } from "@bufbuild/protobuf/wkt";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, expect, test, vi } from "vitest";
import { InstanceSchema } from "@/types/proto-es/v1/instance_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { ScanIntervalInput } from "./ScanIntervalInput";

const mocks = vi.hoisted(() => ({ intervalFeature: true }));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/components/FeatureBadge", () => ({ FeatureBadge: () => null }));
vi.mock("@/stores/app", () => ({
  useAppStore: (selector: (state: unknown) => unknown) =>
    selector({
      hasFeature: (feature: PlanFeature) =>
        feature === PlanFeature.FEATURE_CUSTOM_INSTANCE_SYNC_TIME &&
        mocks.intervalFeature,
    }),
}));

afterEach(() => {
  cleanup();
  mocks.intervalFeature = true;
});

let latest: Duration | undefined;
function Harness({
  seconds,
  allowEdit = true,
}: {
  seconds: number;
  allowEdit?: boolean;
}) {
  const [interval, setInterval] = useState<Duration | undefined>(
    create(DurationSchema, { seconds: BigInt(seconds) })
  );
  latest = interval;
  return (
    <ScanIntervalInput
      instance={create(InstanceSchema)}
      allowEdit={allowEdit}
      scanInterval={interval}
      onScanIntervalChange={setInterval}
    />
  );
}

const toggle = () =>
  screen.getByRole("switch", { name: "instance.scan-interval.self" });

test("requires both the plan feature and edit permission to change the interval", () => {
  mocks.intervalFeature = false;
  const view = render(<Harness seconds={3600} />);
  expect(toggle()).toHaveAttribute("data-disabled");
  expect(screen.getByRole("spinbutton")).toBeDisabled();
  expect(screen.getByRole("spinbutton")).toHaveValue(60);

  mocks.intervalFeature = true;
  view.rerender(<Harness seconds={3600} allowEdit={false} />);
  expect(toggle()).toHaveAttribute("data-disabled");
  expect(screen.getByRole("spinbutton")).toBeDisabled();

  view.rerender(<Harness seconds={3600} />);
  expect(toggle()).not.toHaveAttribute("data-disabled");
  expect(screen.getByRole("spinbutton")).toBeEnabled();
});

test("an interval of zero is off, and turning it on starts from a day", () => {
  render(<Harness seconds={0} />);
  expect(toggle()).not.toBeChecked();
  expect(screen.queryByRole("spinbutton")).toBeNull();
  fireEvent.click(toggle());
  expect(Number(latest?.seconds)).toBe(24 * 60 * 60);
  expect(screen.getByRole("spinbutton")).toHaveValue(24 * 60);
});

test("keeps the last valid interval while the typed one is below the minimum", () => {
  render(<Harness seconds={3600} />);
  expect(toggle()).toBeChecked();
  fireEvent.change(screen.getByRole("spinbutton"), { target: { value: "10" } });
  expect(screen.getByText("instance.scan-interval.min-value")).toBeVisible();
  expect(Number(latest?.seconds)).toBe(3600);
  fireEvent.change(screen.getByRole("spinbutton"), { target: { value: "45" } });
  expect(Number(latest?.seconds)).toBe(45 * 60);
  fireEvent.click(toggle());
  expect(Number(latest?.seconds)).toBe(0);
});
