//nolint:revive
package common

const (
	CELAttributeResourceEnvironmentID       = "resource.environment_id"
	CELAttributeResourceProjectID           = "resource.project_id"
	CELAttributeResourceInstanceID          = "resource.instance_id"
	CELAttributeResourceDatabaseName        = "resource.database_name"
	CELAttributeResourceSchemaName          = "resource.schema_name"
	CELAttributeResourceTableName           = "resource.table_name"
	CELAttributeResourceColumnName          = "resource.column_name"
	CELAttributeResourceSemanticType        = "resource.semantic_type"
	CELAttributeResourceDBEngine            = "resource.db_engine"
	CELAttributeResourceDatabase            = "resource.database" // Full resource name used in IAM policy conditions.
	CELAttributeResourceClassificationLevel = "resource.classification_level"
	CELAttributeResourceDatabaseLabels      = "resource.database_labels"

	CELAttributeStatementAffectedRows = "statement.affected_rows"
	CELAttributeStatementTableRows    = "statement.table_rows"
	CELAttributeStatementSQLType      = "statement.sql_type"
	CELAttributeStatementText         = "statement.text"

	CELAttributeRequestExpirationDays = "request.expiration_days"
	CELAttributeRequestRole           = "request.role"
	CELAttributeRequestUnmask         = "request.unmask"
	CELAttributeRequestExport         = "request.data_export"
	CELAttributeRequestTime           = "request.time"

	CELAttributeRiskLevel   = "risk.level"
	CELAttributeIssueLabels = "issue.labels"
)
