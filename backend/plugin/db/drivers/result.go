package drivers

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	odriver "github.com/bytebase/omni/driver"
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
			Roles:                      roles,
		},
	}
}

// queryOptions maps the product's query context onto the contract's options.
func queryOptions(queryContext db.QueryContext) odriver.QueryOptions {
	opts := odriver.QueryOptions{
		Schema:         queryContext.Schema,
		Limit:          queryContext.Limit,
		Explain:        queryContext.Explain,
		MaxResultBytes: queryContext.MaximumSQLResultSize,
		MaskingEnabled: queryContext.MaskingEnabled,
	}
	// The contract names a format by its enum name, and none as empty.
	if format := queryContext.Option.GetExplainFormat(); format != v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED {
		opts.ExplainFormat = format.String()
	}
	return opts
}

// queryResults converts a script's results into the API's.
func (s spec) queryResults(results []*odriver.Result, maxResultBytes int64) []*v1pb.QueryResult {
	var converted []*v1pb.QueryResult
	for _, result := range results {
		converted = append(converted, s.queryResult(result, maxResultBytes))
	}
	return converted
}

// firstError is the error of the first result that has one.
func firstError(results []*odriver.Result) error {
	for _, result := range results {
		if result.Err != nil {
			return result.Err
		}
	}
	return nil
}

// queryResult converts one statement's result into the API's.
func (s spec) queryResult(result *odriver.Result, maxResultBytes int64) *v1pb.QueryResult {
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
			values[i] = s.rowValue(value)
		}
		out.Rows = append(out.Rows, &v1pb.QueryRow{Values: values})
	}
	// A statement that returns no columns reports a count instead, which the API
	// shows as one "Affected Rows" row. The contract leaves the count nil for a
	// statement the engine states none for, which is not the same as zero.
	affectedRows := result.AffectedRows
	if affectedRows == nil && s.fillZeroAffectedRows && result.Err == nil && !result.Truncated {
		affectedRows = new(int64)
	}
	if len(result.Columns) == 0 && affectedRows != nil {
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
	return out
}

// rowValue converts one cell, writing a timestamp outside
// google.protobuf.Timestamp's years as text where the engine has a spelling.
func (s spec) rowValue(value odriver.Value) *v1pb.RowValue {
	if s.formatTimestamp != nil &&
		(value.Kind == odriver.Timestamp || value.Kind == odriver.TimestampTZ) &&
		timestamppb.New(value.Time).CheckValid() != nil {
		return &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: s.formatTimestamp(value.Time, value.Kind == odriver.TimestampTZ)}}
	}
	return rowValue(value)
}

// rowValue converts one cell of a contract result into the API's RowValue.
func rowValue(value odriver.Value) *v1pb.RowValue {
	switch value.Kind {
	case odriver.Bool:
		return &v1pb.RowValue{Kind: &v1pb.RowValue_BoolValue{BoolValue: value.Bool}}
	case odriver.Bytes:
		return &v1pb.RowValue{Kind: &v1pb.RowValue_BytesValue{BytesValue: value.Bytes}}
	case odriver.Float32:
		return &v1pb.RowValue{Kind: &v1pb.RowValue_FloatValue{FloatValue: float32(value.Float64)}}
	case odriver.Float64:
		return &v1pb.RowValue{Kind: &v1pb.RowValue_DoubleValue{DoubleValue: value.Float64}}
	case odriver.Int32:
		return &v1pb.RowValue{Kind: &v1pb.RowValue_Int32Value{Int32Value: int32(value.Int64)}}
	case odriver.Int64:
		return &v1pb.RowValue{Kind: &v1pb.RowValue_Int64Value{Int64Value: value.Int64}}
	case odriver.Uint32:
		return &v1pb.RowValue{Kind: &v1pb.RowValue_Uint32Value{Uint32Value: uint32(value.Uint64)}}
	case odriver.Uint64:
		return &v1pb.RowValue{Kind: &v1pb.RowValue_Uint64Value{Uint64Value: value.Uint64}}
	case odriver.String:
		return &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: value.String}}
	case odriver.Structured:
		structured, err := structpb.NewValue(value.Structured)
		if err != nil {
			// A value the JSON model cannot hold is reported rather than dropped.
			return &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: fmt.Sprintf("%v", value.Structured)}}
		}
		return &v1pb.RowValue{Kind: &v1pb.RowValue_ValueValue{ValueValue: structured}}
	case odriver.Timestamp:
		return &v1pb.RowValue{Kind: &v1pb.RowValue_TimestampValue{TimestampValue: &v1pb.RowValue_Timestamp{
			GoogleTimestamp: timestamppb.New(value.Time),
			Accuracy:        value.Precision,
		}}}
	case odriver.TimestampTZ:
		zone, offset := value.Time.Zone()
		return &v1pb.RowValue{Kind: &v1pb.RowValue_TimestampTzValue{TimestampTzValue: &v1pb.RowValue_TimestampTZ{
			GoogleTimestamp: timestamppb.New(value.Time),
			Zone:            zone,
			Offset:          int32(offset),
			Accuracy:        value.Precision,
		}}}
	default:
		return nullRowValue
	}
}

var nullRowValue = &v1pb.RowValue{Kind: &v1pb.RowValue_NullValue{NullValue: structpb.NullValue_NULL_VALUE}}

// taskRunSessionReader makes a driver whose engine reports session activity a
// db.TaskRunSessionReader.
type taskRunSessionReader struct{ odriver.ActivityReader }

func (r taskRunSessionReader) TaskRunSession(ctx context.Context, applicationName string) (*v1pb.TaskRunSession, error) {
	activity, err := r.Activity(ctx, applicationName)
	if err != nil {
		return nil, err
	}
	postgres := &v1pb.TaskRunSession_Postgres{}
	if activity.Session != nil {
		postgres.Session = backendSession(activity.Session)
	}
	for _, session := range activity.BlockedSessions {
		postgres.BlockedSessions = append(postgres.BlockedSessions, backendSession(session))
	}
	for _, session := range activity.BlockingSessions {
		postgres.BlockingSessions = append(postgres.BlockingSessions, backendSession(session))
	}
	return &v1pb.TaskRunSession{Session: &v1pb.TaskRunSession_Postgres_{Postgres: postgres}}, nil
}

func backendSession(session *odriver.BackendSession) *v1pb.TaskRunSession_Postgres_Session {
	timestamp := func(t *time.Time) *timestamppb.Timestamp {
		if t == nil {
			return nil
		}
		return timestamppb.New(*t)
	}
	return &v1pb.TaskRunSession_Postgres_Session{
		Pid:             session.PID,
		BlockedByPids:   session.BlockedByPIDs,
		Query:           session.Query,
		State:           session.State,
		WaitEventType:   session.WaitEventType,
		WaitEvent:       session.WaitEvent,
		Datname:         session.Database,
		Usename:         session.User,
		ApplicationName: session.ApplicationName,
		ClientAddr:      session.ClientAddr,
		ClientPort:      session.ClientPort,
		BackendStart:    timestamp(session.BackendStart),
		XactStart:       timestamp(session.XactStart),
		QueryStart:      timestamp(session.QueryStart),
	}
}
