import {
  type ErrorInfo,
  ErrorInfoSchema,
} from "@buf/googleapis_googleapis.bufbuild_es/google/rpc/error_details_pb";
import { Code, ConnectError } from "@connectrpc/connect";

export type CapacityInfo = {
  resource: "seats" | "instances" | "activatedInstances";
  count: number;
  limit: number;
  increase: number;
};

export function parseCapacityInfo(info?: ErrorInfo): CapacityInfo | undefined {
  if (
    info?.domain !== "bytebase.com" ||
    (info.reason !== "CAPACITY_EXCEEDED" &&
      info.reason !== "INSTANCE_LIMIT_EXCEEDED")
  )
    return;
  const { resource, count, limit, increase } = info.metadata;
  if (
    (resource !== "seats" &&
      resource !== "instances" &&
      resource !== "activatedInstances") ||
    (info.reason === "INSTANCE_LIMIT_EXCEEDED" && resource === "seats") ||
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
    .map(parseCapacityInfo)
    .find(Boolean);
}
