import { create } from "@bufbuild/protobuf";
import { UNKNOWN_ID } from "../const";
import { Engine, State } from "../proto-es/v1/common_pb";
import type {
  Instance,
  InstanceResource,
} from "../proto-es/v1/instance_service_pb";
import {
  InstanceResourceSchema,
  InstanceSchema,
} from "../proto-es/v1/instance_service_pb";

export const UNKNOWN_INSTANCE_NAME = `instances/${UNKNOWN_ID}`;
const INSTANCE_NAME_PATTERN =
  /^(?:instances|projects\/[^/]+\/instances)\/[^/]+$/;

export const unknownInstance = (): Instance => {
  return create(InstanceSchema, {
    name: UNKNOWN_INSTANCE_NAME,
    state: State.ACTIVE,
    engine: Engine.MYSQL,
  });
};

export const unknownInstanceResource = (): InstanceResource => {
  return create(InstanceResourceSchema, {
    name: UNKNOWN_INSTANCE_NAME,
    engine: Engine.MYSQL,
    activation: true,
  });
};

export const isValidInstanceName = (name: unknown): name is string => {
  return (
    typeof name === "string" &&
    INSTANCE_NAME_PATTERN.test(name) &&
    name !== UNKNOWN_INSTANCE_NAME
  );
};

export const defaultCharsetOfEngineV1 = (engine: Engine): string => {
  switch (engine) {
    case Engine.MYSQL:
    case Engine.TIDB:
    case Engine.MARIADB:
    case Engine.OCEANBASE:
      return "utf8mb4";
    case Engine.POSTGRES:
    case Engine.COCKROACHDB:
    case Engine.ORACLE:
      return "UTF8";
    case Engine.REDSHIFT:
      return "UNICODE";
    case Engine.HIVE:
      return "default";
  }
  return "";
};

export const defaultCollationOfEngineV1 = (engine: Engine): string => {
  switch (engine) {
    case Engine.MYSQL:
    case Engine.TIDB:
    case Engine.MARIADB:
    case Engine.OCEANBASE:
      return "utf8mb4_general_ci";
    case Engine.ORACLE:
      return "BINARY_CI";
    case Engine.HIVE:
      return "default";
  }
  // Postgres gets no default: its own might be UNSET (denoted by "C"), and an
  // explicit one such as "en_US.UTF-8" fails if the instance lacks it.
  return "";
};
