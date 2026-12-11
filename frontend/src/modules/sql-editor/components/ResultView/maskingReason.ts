import type { MaskingReason } from "@/types/proto-es/v1/sql_service_pb";

// An unmasked result column carries an empty reason. A global masking rule or a
// multi-source column masks without a semantic type, so any of these fields
// marks the column as masked.
export const isMaskedColumnReason = (
  reason: MaskingReason | undefined
): reason is MaskingReason =>
  !!reason &&
  !!(
    reason.semanticTypeId ||
    reason.maskingRuleId ||
    reason.algorithm ||
    reason.context
  );
