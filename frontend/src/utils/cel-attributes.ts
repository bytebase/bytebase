// CEL attribute names for resource scope.
export const CEL_ATTRIBUTE_RESOURCE_ENVIRONMENT_ID = "resource.environment_id";
export const CEL_ATTRIBUTE_RESOURCE_PROJECT_ID = "resource.project_id";
export const CEL_ATTRIBUTE_RESOURCE_INSTANCE_ID = "resource.instance_id";
export const CEL_ATTRIBUTE_RESOURCE_DATABASE_NAME = "resource.database_name";
export const CEL_ATTRIBUTE_RESOURCE_SCHEMA_NAME = "resource.schema_name";
export const CEL_ATTRIBUTE_RESOURCE_TABLE_NAME = "resource.table_name";
export const CEL_ATTRIBUTE_RESOURCE_COLUMN_NAME = "resource.column_name";
export const CEL_ATTRIBUTE_RESOURCE_DB_ENGINE = "resource.db_engine";
export const CEL_ATTRIBUTE_RESOURCE_DATABASE = "resource.database";
// Deprecated alias of CEL_ATTRIBUTE_RESOURCE_TAG_LEVEL; the server still
// compiles it, so the editors parse it but do not offer it.
export const CEL_ATTRIBUTE_RESOURCE_CLASSIFICATION_LEVEL =
  "resource.classification_level";
// The column's semantic type ID, "" when unset.
export const CEL_ATTRIBUTE_RESOURCE_TAG_SEMANTIC_TYPE =
  "resource.tags.bb.semantic_type";
// The column's effective level: the highest bb.level across its database,
// schema, table, and column; 0 when untagged.
export const CEL_ATTRIBUTE_RESOURCE_TAG_LEVEL = "resource.tags.bb.level";
export const CEL_ATTRIBUTE_RESOURCE_DATABASE_LABELS =
  "resource.database_labels";

// CEL attribute names for statement scope.
export const CEL_ATTRIBUTE_STATEMENT_AFFECTED_ROWS = "statement.affected_rows";
export const CEL_ATTRIBUTE_STATEMENT_TABLE_ROWS = "statement.table_rows";
export const CEL_ATTRIBUTE_STATEMENT_SQL_TYPE = "statement.sql_type";
export const CEL_ATTRIBUTE_STATEMENT_TEXT = "statement.text";

// CEL attribute names for request scope.
export const CEL_ATTRIBUTE_REQUEST_EXPIRATION_DAYS = "request.expiration_days";
export const CEL_ATTRIBUTE_REQUEST_ROLE = "request.role";
export const CEL_ATTRIBUTE_REQUEST_UNMASK = "request.unmask";
export const CEL_ATTRIBUTE_REQUEST_EXPORT = "request.data_export";
export const CEL_ATTRIBUTE_REQUEST_TIME = "request.time";

// CEL attribute names for issue scope.
export const CEL_ATTRIBUTE_ISSUE_LABELS = "issue.labels";

// CEL attribute names for risk scope.
export const CEL_ATTRIBUTE_RISK_LEVEL = "risk.level";
