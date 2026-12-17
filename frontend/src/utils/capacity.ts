import {
  type ErrorInfo,
  ErrorInfoSchema,
} from "@buf/googleapis_googleapis.bufbuild_es/google/rpc/error_details_pb";
import type { Status } from "@buf/googleapis_googleapis.bufbuild_es/google/rpc/status_pb";
import { anyUnpack } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import type { TFunction } from "i18next";

export type CapacityInfo = {
  resource: "seats" | "instances" | "activatedInstances";
  count: number;
  limit: number;
  increase: number;
};

function parseCapacityInfo(info: ErrorInfo): CapacityInfo | undefined {
  if (info.domain !== "bytebase.com") return;
  const { resource, count, limit, increase } = info.metadata;
  if (
    (resource !== "seats" &&
      resource !== "instances" &&
      resource !== "activatedInstances") ||
    ![count, limit, increase].every(
      (value) => /^\d+$/.test(value) && Number.isSafeInteger(Number(value))
    ) ||
    Number(increase) < 1 ||
    Number(count) + Number(increase) <= Number(limit)
  )
    return;
  return {
    resource,
    count: Number(count),
    limit: Number(limit),
    increase: Number(increase),
  };
}

export function capacityFromError(error: unknown): CapacityInfo | undefined {
  if (!(error instanceof ConnectError) || error.code !== Code.ResourceExhausted)
    return;
  return error
    .findDetails(ErrorInfoSchema)
    .filter((info) => info.reason === "CAPACITY_EXCEEDED")
    .map(parseCapacityInfo)
    .find(Boolean);
}

export function capacityFromImportStatus(
  status?: Status
): CapacityInfo | undefined {
  if (status?.code !== Code.ResourceExhausted) return;
  for (const detail of status.details) {
    try {
      const info = anyUnpack(detail, ErrorInfoSchema);
      if (info?.reason !== "INSTANCE_LIMIT_EXCEEDED") continue;
      const capacity = parseCapacityInfo(info);
      if (capacity && capacity.resource !== "seats") return capacity;
    } catch {
      // A malformed detail is not evidence of a capacity failure.
    }
  }
}

export function capacityMessage(
  t: TFunction,
  capacity: CapacityInfo,
  manageSeats = false
) {
  switch (capacity.resource) {
    case "seats":
      return {
        title: t("subscription.usage.user-count.title"),
        help: manageSeats
          ? t("subscription.usage.manage-seats")
          : t("subscription.usage.free-seats"),
      };
    case "activatedInstances":
      return {
        title: t("subscription.usage.activation-limit"),
        help: t("subscription.usage.free-activations"),
      };
    case "instances":
      return {
        title: t("subscription.usage.instance-count.title"),
        help: t("instance.neon.import.failed.limit-help"),
      };
  }
}
