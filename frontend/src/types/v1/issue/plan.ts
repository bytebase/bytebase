import { create as createProto } from "@bufbuild/protobuf";
import { UNKNOWN_ID } from "@/types/const";
import type { Plan } from "@/types/proto-es/v1/plan_service_pb";
import { PlanSchema } from "@/types/proto-es/v1/plan_service_pb";

export const UNKNOWN_PLAN_NAME = `projects/${UNKNOWN_ID}/plans/${UNKNOWN_ID}`;

export const unknownPlan = (): Plan => {
  return createProto(PlanSchema, {
    name: UNKNOWN_PLAN_NAME,
  });
};
