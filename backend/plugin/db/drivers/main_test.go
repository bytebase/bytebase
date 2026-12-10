package drivers

import (
	"context"
	"io"
	"testing"

	odriver "github.com/bytebase/omni/driver"
	metadatapb "github.com/bytebase/omni/metadata"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
)

func TestMain(m *testing.M) { testcontainer.Main(m) }

// fakeDriver is an omni driver whose sessions and Execute a test scripts. It
// hands out sessions in order, then fresh ones.
type fakeDriver struct {
	sessions   []*fakeSession
	opened     int
	execScript string
	execOpts   odriver.ExecuteOptions
	execFn     func(script string, opts odriver.ExecuteOptions) (int64, error)
	pingErr    error
	sessionErr error
	closed     bool
}

func (f *fakeDriver) Ping(context.Context) error { return f.pingErr }
func (f *fakeDriver) Close() error {
	f.closed = true
	return nil
}

func (*fakeDriver) SyncInstance(context.Context) (*odriver.Instance, error) { return nil, nil }
func (*fakeDriver) SyncDatabase(context.Context) (*metadatapb.DatabaseSchemaMetadata, error) {
	return nil, nil
}
func (*fakeDriver) Dump(context.Context, io.Writer, *metadatapb.DatabaseSchemaMetadata) error {
	return nil
}

func (f *fakeDriver) Session(context.Context) (odriver.Session, error) {
	f.opened++
	if f.sessionErr != nil {
		return nil, f.sessionErr
	}
	if len(f.sessions) == 0 {
		return &fakeSession{}, nil
	}
	s := f.sessions[0]
	f.sessions = f.sessions[1:]
	return s, nil
}

func (f *fakeDriver) Execute(_ context.Context, script string, opts odriver.ExecuteOptions) (int64, error) {
	f.execScript, f.execOpts = script, opts
	if f.execFn != nil {
		return f.execFn(script, opts)
	}
	return 0, nil
}

// fakeSession answers each statement with queryFn, else with results, else
// with an empty result for the statement.
type fakeSession struct {
	statements []string
	opts       odriver.QueryOptions
	results    []*odriver.Result
	queryFn    func(ctx context.Context, statement string) ([]*odriver.Result, error)
	closed     bool
}

func (s *fakeSession) Query(ctx context.Context, statement string, opts odriver.QueryOptions) ([]*odriver.Result, error) {
	s.statements = append(s.statements, statement)
	s.opts = opts
	if s.queryFn != nil {
		return s.queryFn(ctx, statement)
	}
	if s.results != nil {
		return s.results, nil
	}
	return []*odriver.Result{{Statement: statement}}, nil
}

func (s *fakeSession) Close() error {
	s.closed = true
	return nil
}

// fakeOmni is a Driver over the fake with the spec under test.
func fakeOmni(s spec, f odriver.Driver) *Driver {
	return &Driver{spec: s, Driver: f}
}
