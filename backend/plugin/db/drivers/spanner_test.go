package drivers

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	odriver "github.com/bytebase/omni/driver"
	spannerdriver "github.com/bytebase/omni/spanner/driver"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

func TestSpannerRowValue(t *testing.T) {
	tests := []struct {
		name  string
		value odriver.Value
		want  string
	}{
		{name: "null", value: odriver.Value{Kind: odriver.Null}, want: "null"},
		{name: "bool", value: odriver.Value{Kind: odriver.Bool, Bool: true}, want: "bool"},
		{name: "bytes", value: odriver.Value{Kind: odriver.Bytes, Bytes: []byte("hi")}, want: "bytes"},
		{name: "double", value: odriver.Value{Kind: odriver.Float64, Float64: 1.5}, want: "double"},
		{name: "int64", value: odriver.Value{Kind: odriver.Int64, Int64: 42}, want: "int64"},
		{name: "text", value: odriver.Value{Kind: odriver.String, String: "x"}, want: "string"},
		{name: "date is text", value: odriver.Value{Kind: odriver.String, String: "2024-01-15"}, want: "string"},
		{
			name:  "timestamp",
			value: odriver.Value{Kind: odriver.Timestamp, Time: time.Date(2024, 1, 15, 10, 30, 45, 123456000, time.UTC), Precision: 6},
			want:  "timestamp",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := spannerRowValue(test.value)
			require.NotNil(t, got)
			switch test.want {
			case "null":
				require.Equal(t, util.NullRowValue, got)
			case "bool":
				require.True(t, got.GetBoolValue())
			case "bytes":
				require.Equal(t, []byte("hi"), got.GetBytesValue())
			case "double":
				require.Equal(t, 1.5, got.GetDoubleValue())
			case "int64":
				require.Equal(t, int64(42), got.GetInt64Value())
			case "string":
				require.Equal(t, test.value.String, got.GetStringValue())
			case "timestamp":
				require.Equal(t, timestamppb.New(test.value.Time), got.GetTimestampValue().GetGoogleTimestamp())
				require.Equal(t, int32(6), got.GetTimestampValue().GetAccuracy())
			default:
				t.Fatalf("unknown want %q", test.want)
			}
		})
	}
}

func TestSpannerConfig(t *testing.T) {
	config := db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			ProjectId:  "p",
			InstanceId: "i",
			Host:       "10.0.0.1",
			Port:       "443",
			IamExtension: &storepb.DataSource_GcpCredential{
				GcpCredential: &storepb.DataSource_GCPCredential{Content: `{"type":"authorized_user"}`},
			},
			ExtraConnectionParameters: map[string]string{"unknown": "x"},
		},
		ConnectionContext: db.ConnectionContext{DatabaseName: "d"},
	}
	got, err := spannerConfig(config)
	require.NoError(t, err)
	require.Equal(t, "p", got.Params[spannerdriver.ParamProject])
	require.Equal(t, "i", got.Params[spannerdriver.ParamInstance])
	require.Equal(t, "d", got.Database)
	require.Equal(t, "10.0.0.1", got.Host)
	require.Equal(t, "443", got.Port)
	require.Equal(t, `{"type":"authorized_user"}`, got.Password, "the data source's credential is the driver's password")
	require.Equal(t, "x", got.Params["unknown"])
	require.Nil(t, got.TLS, "TLS stays the client's unless the caller asks for it")

	config.Password = `{"type":"service_account"}`
	got, err = spannerConfig(config)
	require.NoError(t, err)
	require.Equal(t, `{"type":"service_account"}`, got.Password)

	config.DataSource.UseSsl = true
	config.DataSource.VerifyTlsCertificate = true
	got, err = spannerConfig(config)
	require.NoError(t, err)
	require.NotNil(t, got.TLS)
	tlsConfig, err := got.TLS("10.0.0.1")
	require.NoError(t, err)
	require.Equal(t, "10.0.0.1", tlsConfig.ServerName)
}

type fakeSpannerSession struct {
	gotOpts odriver.QueryOptions
	results []*odriver.Result
	closed  bool
}

func (s *fakeSpannerSession) Query(_ context.Context, _ string, opts odriver.QueryOptions) ([]*odriver.Result, error) {
	s.gotOpts = opts
	return s.results, nil
}

func (s *fakeSpannerSession) Close() error {
	s.closed = true
	return nil
}

type fakeSpannerDriver struct {
	session     *fakeSpannerSession
	executeOpts odriver.ExecuteOptions
}

func (*fakeSpannerDriver) Ping(context.Context) error { return nil }
func (*fakeSpannerDriver) Close() error               { return nil }
func (f *fakeSpannerDriver) Session(context.Context) (odriver.Session, error) {
	return f.session, nil
}

func (f *fakeSpannerDriver) Execute(_ context.Context, script string, opts odriver.ExecuteOptions) (int64, error) {
	f.executeOpts = opts
	opts.Log.TransactionControl(odriver.Begin, nil)
	opts.Log.CommandExecute(odriver.Command{Text: script, ByteStart: 0, ByteEnd: len(script)})
	opts.Log.CommandResponse(1, []int64{1}, nil)
	opts.Log.TransactionControl(odriver.Commit, nil)
	return 1, nil
}

func TestSpannerAdapterSeam(t *testing.T) {
	ctx := context.Background()
	sess := &fakeSpannerSession{
		results: []*odriver.Result{
			{
				Statement: "SELECT 1",
				Columns:   []odriver.Column{{Name: "n", TypeName: "INT64"}},
				Rows:      [][]odriver.Value{{{Kind: odriver.Int64, Int64: 1}}},
				Plan:      &odriver.Plan{Format: "JSON"},
			},
			{Statement: "CREATE TABLE T (Id INT64) PRIMARY KEY (Id)"},
		},
	}
	impl := &fakeSpannerDriver{session: sess}
	d := &Driver{spec: spannerSpec, OmniAdapter: util.OmniAdapter{Driver: impl}}

	got, err := d.QueryConn(ctx, "SELECT 1", db.QueryContext{Limit: 2, Explain: true, MaximumSQLResultSize: 2048})
	require.NoError(t, err)
	require.True(t, sess.closed, "each query runs on a session of its own")
	require.Equal(t, odriver.QueryOptions{Limit: 2, Explain: true, MaxResultBytes: 2048}, sess.gotOpts)
	require.Len(t, got, 2)
	require.Equal(t, &v1pb.QueryResult_QueryPlan{Format: v1pb.QueryOption_JSON}, got[0].QueryPlan)
	require.Empty(t, got[1].ColumnNames, "a statement without a count reports no affected rows")

	var logs []*storepb.TaskRunLog
	affected, err := d.Execute(ctx, "-- txn-mode=off\nUPDATE Singers SET FirstName = 'a' WHERE SingerId = 1", db.ExecuteOptions{
		CreateDatabase: true,
		MaximumRetries: 2,
		CreateTaskRunLog: func(_ time.Time, entry *storepb.TaskRunLog) error {
			logs = append(logs, entry)
			return nil
		},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), affected)
	require.Equal(t, odriver.AutoCommit, impl.executeOpts.Transaction)
	require.True(t, impl.executeOpts.CreateDatabase)
	require.Equal(t, 2, impl.executeOpts.MaxRetries)
	require.Len(t, logs, 2, "Spanner logs transaction control entries only")
	require.Equal(t, storepb.TaskRunLog_TransactionControl_BEGIN, logs[0].GetTransactionControl().GetType())
	require.Equal(t, storepb.TaskRunLog_TransactionControl_COMMIT, logs[1].GetTransactionControl().GetType())
}
