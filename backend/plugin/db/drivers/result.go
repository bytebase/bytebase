package drivers

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	odriver "github.com/bytebase/omni/driver"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

// instanceMetadata converts the contract's instance into Bytebase's.
func instanceMetadata(instance *odriver.Instance) *db.InstanceMetadata {
	var roles []*storepb.InstanceRole
	for _, role := range instance.Roles {
		roles = append(roles, &storepb.InstanceRole{
			Name:            role.Name,
			ConnectionLimit: role.ConnectionLimit,
			ValidUntil:      role.ValidUntil,
			Attribute:       role.Attribute,
		})
	}
	return &db.InstanceMetadata{
		Version:   instance.Version,
		Databases: instance.Databases,
		Metadata: &storepb.Instance{
			MysqlLowerCaseTableNames:   instance.LowerCaseTableNames,
			CaseSensitiveDatabaseNames: instance.CaseSensitiveDatabaseNames,
			MysqlForeignKeyChecks:      instance.ForeignKeyChecks,
			Roles:                      roles,
		},
	}
}

// queryOptions maps the product's query context onto the contract's options.
func queryOptions(queryContext db.QueryContext) odriver.QueryOptions {
	return odriver.QueryOptions{
		Schema:         cmp.Or(queryContext.Container, queryContext.Schema),
		Limit:          queryContext.Limit,
		Explain:        queryContext.Explain,
		ExplainFormat:  db.ExplainFormat(queryContext.Option.GetExplainFormat()),
		MaxResultBytes: queryContext.MaximumSQLResultSize,
		MaskingEnabled: queryContext.MaskingEnabled,
		AllNodes:       queryContext.Option.GetRedisRunCommandsOn() == v1pb.QueryOption_ALL_NODES,
	}
}

// queryResults converts a script's results into the API's.
func queryResults(results []*odriver.Result, maxResultBytes int64) []*v1pb.QueryResult {
	var converted []*v1pb.QueryResult
	for _, result := range results {
		converted = append(converted, queryResult(result, maxResultBytes))
	}
	return converted
}

// queryResult converts one statement's result into the API's.
func queryResult(result *odriver.Result, maxResultBytes int64) *v1pb.QueryResult {
	out := &v1pb.QueryResult{
		Statement: result.Statement,
		Latency:   durationpb.New(result.Latency),
	}
	for _, column := range result.Columns {
		out.ColumnNames = append(out.ColumnNames, column.Name)
	}
	if slices.ContainsFunc(result.Columns, func(column odriver.Column) bool { return column.TypeName != "" }) {
		for _, column := range result.Columns {
			out.ColumnTypeNames = append(out.ColumnTypeNames, column.TypeName)
		}
	}
	for _, row := range result.Rows {
		values := make([]*v1pb.RowValue, len(row))
		for i, value := range row {
			values[i] = RowValue(value)
		}
		out.Rows = append(out.Rows, &v1pb.QueryRow{Values: values})
	}
	// A statement that returns no columns reports a count instead, which the API
	// shows as one "Affected Rows" row. The count is nil where the driver cannot
	// read one, which is not the same as zero.
	if affectedRows := result.AffectedRows; len(result.Columns) == 0 && affectedRows != nil {
		out.ColumnNames = []string{"Affected Rows"}
		out.ColumnTypeNames = []string{"INT"}
		out.Rows = []*v1pb.QueryRow{{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_Int64Value{Int64Value: *affectedRows}}}}}
	}
	out.RowsCount = int64(len(out.Rows))
	for _, message := range result.Messages {
		out.Messages = append(out.Messages, &v1pb.QueryResult_Message{
			Level:   v1pb.QueryResult_Message_Level(v1pb.QueryResult_Message_Level_value[message.Level]),
			Content: message.Content,
		})
	}
	// A format the enum does not name is left unspecified, which is the answer
	// for MySQL's omitted FORMAT: it follows the session's explain_format, so the
	// statement does not settle it, and the viewer reads unknown as text.
	if plan := result.Plan; plan != nil && result.Err == nil {
		out.QueryPlan = &v1pb.QueryResult_QueryPlan{
			Format:   v1pb.QueryOption_ExplainFormat(v1pb.QueryOption_ExplainFormat_value[strings.ToUpper(plan.Format)]),
			Executed: plan.Executed,
			Content:  plan.Content,
		}
	}
	if result.Truncated {
		out.Error = fmt.Sprintf("Output of query exceeds max allowed output size of %dMB", maxResultBytes/1024/1024)
	} else {
		out.Error = errorString(result.Err)
	}
	var pgErr *pgconn.PgError
	if errors.As(result.Err, &pgErr) {
		out.DetailedError = postgresErrorDetail(pgErr)
	}
	return out
}

func postgresErrorDetail(pgErr *pgconn.PgError) *v1pb.QueryResult_PostgresError_ {
	return &v1pb.QueryResult_PostgresError_{
		PostgresError: &v1pb.QueryResult_PostgresError{
			Severity:         pgErr.Severity,
			Code:             pgErr.Code,
			Message:          pgErr.Message,
			Detail:           pgErr.Detail,
			Hint:             pgErr.Hint,
			Position:         pgErr.Position,
			InternalPosition: pgErr.InternalPosition,
			InternalQuery:    pgErr.InternalQuery,
			Where:            pgErr.Where,
			SchemaName:       pgErr.SchemaName,
			TableName:        pgErr.TableName,
			ColumnName:       pgErr.ColumnName,
			DataTypeName:     pgErr.DataTypeName,
			ConstraintName:   pgErr.ConstraintName,
			File:             pgErr.File,
			Line:             pgErr.Line,
			Routine:          pgErr.Routine,
		},
	}
}

// RowValue converts one cell of a contract result into the API's RowValue.
func RowValue(value odriver.Value) *v1pb.RowValue {
	if value.Kind == odriver.Null {
		return nullRowValue
	}
	var rv v1pb.RowValue
	SetRowValue(&rv, value)
	return &rv
}

// SetRowValue populates dst from one cell of a contract result, reusing scalar
// oneof wrappers already stored in dst when their kind matches. Callers must
// not pass the shared nullRowValue as dst.
func SetRowValue(dst *v1pb.RowValue, value odriver.Value) {
	switch value.Kind {
	case odriver.Bool:
		if v, ok := dst.Kind.(*v1pb.RowValue_BoolValue); ok {
			v.BoolValue = value.Bool
		} else {
			dst.Kind = &v1pb.RowValue_BoolValue{BoolValue: value.Bool}
		}
	case odriver.Bytes:
		if v, ok := dst.Kind.(*v1pb.RowValue_BytesValue); ok {
			v.BytesValue = value.Bytes
		} else {
			dst.Kind = &v1pb.RowValue_BytesValue{BytesValue: value.Bytes}
		}
	case odriver.Float32:
		if v, ok := dst.Kind.(*v1pb.RowValue_FloatValue); ok {
			v.FloatValue = float32(value.Float64)
		} else {
			dst.Kind = &v1pb.RowValue_FloatValue{FloatValue: float32(value.Float64)}
		}
	case odriver.Float64:
		if v, ok := dst.Kind.(*v1pb.RowValue_DoubleValue); ok {
			v.DoubleValue = value.Float64
		} else {
			dst.Kind = &v1pb.RowValue_DoubleValue{DoubleValue: value.Float64}
		}
	case odriver.Int32:
		if v, ok := dst.Kind.(*v1pb.RowValue_Int32Value); ok {
			v.Int32Value = int32(value.Int64)
		} else {
			dst.Kind = &v1pb.RowValue_Int32Value{Int32Value: int32(value.Int64)}
		}
	case odriver.Int64:
		if v, ok := dst.Kind.(*v1pb.RowValue_Int64Value); ok {
			v.Int64Value = value.Int64
		} else {
			dst.Kind = &v1pb.RowValue_Int64Value{Int64Value: value.Int64}
		}
	case odriver.Uint32:
		if v, ok := dst.Kind.(*v1pb.RowValue_Uint32Value); ok {
			v.Uint32Value = uint32(value.Uint64)
		} else {
			dst.Kind = &v1pb.RowValue_Uint32Value{Uint32Value: uint32(value.Uint64)}
		}
	case odriver.Uint64:
		if v, ok := dst.Kind.(*v1pb.RowValue_Uint64Value); ok {
			v.Uint64Value = value.Uint64
		} else {
			dst.Kind = &v1pb.RowValue_Uint64Value{Uint64Value: value.Uint64}
		}
	case odriver.String:
		if v, ok := dst.Kind.(*v1pb.RowValue_StringValue); ok {
			v.StringValue = value.String
		} else {
			dst.Kind = &v1pb.RowValue_StringValue{StringValue: value.String}
		}
	case odriver.Structured:
		structured, err := structpb.NewValue(value.Structured)
		if err != nil {
			// A value the JSON model cannot hold is reported rather than dropped.
			dst.Kind = &v1pb.RowValue_StringValue{StringValue: fmt.Sprintf("%v", value.Structured)}
			return
		}
		dst.Kind = &v1pb.RowValue_ValueValue{ValueValue: structured}
	case odriver.Timestamp:
		dst.Kind = &v1pb.RowValue_TimestampValue{TimestampValue: &v1pb.RowValue_Timestamp{
			GoogleTimestamp: timestamppb.New(value.Time),
			Accuracy:        value.Precision,
		}}
	case odriver.TimestampTZ:
		zone, offset := value.Time.Zone()
		dst.Kind = &v1pb.RowValue_TimestampTzValue{TimestampTzValue: &v1pb.RowValue_TimestampTZ{
			GoogleTimestamp: timestamppb.New(value.Time),
			Zone:            zone,
			Offset:          int32(offset),
			Accuracy:        value.Precision,
		}}
	default:
		dst.Kind = nullRowValueKind
	}
}

var (
	nullRowValueKind = &v1pb.RowValue_NullValue{NullValue: structpb.NullValue_NULL_VALUE}
	nullRowValue     = &v1pb.RowValue{Kind: nullRowValueKind}
)
