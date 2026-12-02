import type { DatabaseResource } from "@/types";
import type {
  ColumnCatalog,
  ObjectSchema,
  TableCatalog,
} from "@/types/proto-es/v1/database_catalog_service_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";

export type MaskDataTarget = TableCatalog | ColumnCatalog | ObjectSchema;

export interface MaskData {
  schema: string;
  table: string;
  column: string;
  // Tables carry no semantic type.
  disableSemanticType?: boolean;
  semanticTypeId: string;
  // Document fields (ObjectSchema nodes) carry no level.
  disableLevel?: boolean;
  // The bb.level attached to the target itself; 0 when none is.
  level: number;
  target: MaskDataTarget;
}

export interface SensitiveColumn {
  database: Database;
  maskData: MaskData;
}

export interface ClassificationLevel {
  operator: string;
  value: number;
}

export interface ExemptionGrant {
  id: string;
  description: string;
  expirationTimestamp?: number;
  rawExpression: string;
  // Undefined when the CEL scope cannot be summarized; an empty list covers
  // all databases.
  databaseResources?: DatabaseResource[];
  // The condition portion of the CEL expression, excluding request.time.
  // Used as fallback display when databaseResources can't be parsed.
  conditionExpression: string;
  classificationLevel?: ClassificationLevel;
  // TODO(BYT-9098): Add grantedBy (creator) and grantedAt (creation timestamp)
  // for auditability. Requires proto change: MaskingExemptionPolicy_Exemption
  // currently only stores members + condition. The DB policy table only has
  // updated_at, no created_at or creator. Needs schema migration + proto update.
}

// Raw parsed entry before grouping. Inherits grant fields but omits
// id and classificationLevel which are computed during groupByMember.
export interface AccessUser
  extends Omit<ExemptionGrant, "id" | "classificationLevel"> {
  type: "user" | "group";
  member: string;
}

export interface ExemptionMember {
  type: "user" | "group";
  member: string;
  grants: ExemptionGrant[];
  databaseNames: string[];
  neverExpires: boolean;
  nearestExpiration?: number;
}
