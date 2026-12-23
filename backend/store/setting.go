package store

import (
	"context"
	"database/sql"
	"log/slog"
	"math"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// SettingMessage is the message of setting.
type SettingMessage struct {
	Name      storepb.SettingName
	Workspace string
	Value     proto.Message
}

var errSettingValueInvalid = errors.New("the stored setting value is invalid")

func getSettingMessage(name storepb.SettingName) (proto.Message, error) {
	switch name {
	case storepb.SettingName_WORKSPACE_PROFILE:
		return &storepb.WorkspaceProfileSetting{}, nil
	case storepb.SettingName_APP_IM:
		return &storepb.AppIMSetting{}, nil
	case storepb.SettingName_SYSTEM:
		return &storepb.SystemSetting{}, nil
	case storepb.SettingName_WORKSPACE_APPROVAL:
		return &storepb.WorkspaceApprovalSetting{}, nil
	case storepb.SettingName_SEMANTIC_TYPES:
		return &storepb.SemanticTypeSetting{}, nil
	case storepb.SettingName_DATA_CLASSIFICATION:
		return &storepb.DataClassificationSetting{}, nil
	case storepb.SettingName_AI:
		return &storepb.AISetting{}, nil
	case storepb.SettingName_ENVIRONMENT:
		return &storepb.EnvironmentSetting{}, nil
	case storepb.SettingName_EMAIL:
		return &storepb.EmailSetting{}, nil
	case storepb.SettingName_MCP:
		return &storepb.MCPSetting{}, nil
	case storepb.SettingName_EXPORT:
		return &storepb.ExportSetting{}, nil
	default:
		return nil, errors.Errorf("unknown setting name: %v", name)
	}
}

// getSQLResultSize gets the valid data_export_result_size from the workspace profile setting.
func getSQLResultSize(workspaceProfile *storepb.WorkspaceProfileSetting) int64 {
	if size := workspaceProfile.GetSqlResultSize(); size > 0 {
		return size
	}
	return common.DefaultMaximumSQLResultSize
}

// getQueryTimeoutInSeconds gets the valid query_timeout from the workspace profile setting.
func getQueryTimeoutInSeconds(workspaceProfile *storepb.WorkspaceProfileSetting) int64 {
	if seconds := workspaceProfile.GetQueryTimeout().GetSeconds(); seconds > 0 {
		return seconds
	}
	return math.MaxInt64
}

// GetWorkspaceProfileSetting gets the workspace profile setting payload.
func (s *Store) GetWorkspaceProfileSetting(ctx context.Context, workspaceID string) (*storepb.WorkspaceProfileSetting, error) {
	setting, err := s.GetSetting(ctx, workspaceID, storepb.SettingName_WORKSPACE_PROFILE)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get setting %v", storepb.SettingName_WORKSPACE_PROFILE)
	}
	if setting == nil {
		return nil, errors.Errorf("cannot find setting %v", storepb.SettingName_WORKSPACE_PROFILE)
	}

	val, ok := setting.Value.(*storepb.WorkspaceProfileSetting)
	if !ok {
		return nil, errors.Errorf("invalid setting value type for %s", storepb.SettingName_WORKSPACE_PROFILE)
	}
	return val, nil
}

func (s *Store) GetAppIMSetting(ctx context.Context, workspaceID string) (*storepb.AppIMSetting, error) {
	setting, err := s.GetSetting(ctx, workspaceID, storepb.SettingName_APP_IM)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get setting %v", storepb.SettingName_APP_IM)
	}
	if setting == nil {
		return nil, errors.Errorf("cannot find setting %v", storepb.SettingName_APP_IM)
	}

	val, ok := setting.Value.(*storepb.AppIMSetting)
	if !ok {
		return nil, errors.Errorf("invalid setting value type for %s", storepb.SettingName_APP_IM)
	}
	return val, nil
}

func (s *Store) GetSystemSetting(ctx context.Context, workspaceID string) (*storepb.SystemSetting, error) {
	setting, err := s.GetSetting(ctx, workspaceID, storepb.SettingName_SYSTEM)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get setting %v", storepb.SettingName_SYSTEM)
	}
	if setting == nil {
		return nil, errors.Errorf("cannot find setting %v", storepb.SettingName_SYSTEM)
	}

	val, ok := setting.Value.(*storepb.SystemSetting)
	if !ok {
		return nil, errors.Errorf("invalid setting value type for %s", storepb.SettingName_SYSTEM)
	}
	return val, nil
}

// UpdateLicense updates the license in SYSTEM setting.
func (s *Store) UpdateLicense(ctx context.Context, workspaceID string, license string) error {
	setting, err := s.GetSetting(ctx, workspaceID, storepb.SettingName_SYSTEM)
	if err != nil {
		return errors.Wrap(err, "failed to get system setting")
	}
	if setting == nil {
		return errors.Errorf("system setting not found")
	}
	systemSetting, ok := setting.Value.(*storepb.SystemSetting)
	if !ok {
		return errors.Errorf("invalid system setting value type for %s", storepb.SettingName_SYSTEM)
	}

	systemSetting.License = license
	if _, err := s.UpsertSetting(ctx, &SettingMessage{
		Name:      storepb.SettingName_SYSTEM,
		Workspace: setting.Workspace,
		Value:     systemSetting,
	}); err != nil {
		return errors.Wrap(err, "failed to upsert system setting")
	}
	return nil
}

// GetWorkspaceApprovalSetting gets the workspace approval setting.
func (s *Store) GetWorkspaceApprovalSetting(ctx context.Context, workspaceID string) (*storepb.WorkspaceApprovalSetting, error) {
	setting, err := s.GetSetting(ctx, workspaceID, storepb.SettingName_WORKSPACE_APPROVAL)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get setting %v", storepb.SettingName_WORKSPACE_APPROVAL)
	}
	if setting == nil {
		return nil, errors.Errorf("cannot find setting %v", storepb.SettingName_WORKSPACE_APPROVAL)
	}

	val, ok := setting.Value.(*storepb.WorkspaceApprovalSetting)
	if !ok {
		return nil, errors.Errorf("invalid setting value type for %s", storepb.SettingName_WORKSPACE_APPROVAL)
	}
	return val, nil
}

// GetSemanticTypesSetting gets the semantic types setting.
func (s *Store) GetSemanticTypesSetting(ctx context.Context, workspaceID string) (*storepb.SemanticTypeSetting, error) {
	setting, err := s.GetSetting(ctx, workspaceID, storepb.SettingName_SEMANTIC_TYPES)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get setting %v", storepb.SettingName_SEMANTIC_TYPES)
	}
	if setting == nil {
		return &storepb.SemanticTypeSetting{}, nil
	}

	val, ok := setting.Value.(*storepb.SemanticTypeSetting)
	if !ok {
		return nil, errors.Errorf("invalid setting value type for %s", storepb.SettingName_SEMANTIC_TYPES)
	}
	return val, nil
}

// GetDataClassificationSetting gets the data classification setting.
func (s *Store) GetDataClassificationSetting(ctx context.Context, workspaceID string) (*storepb.DataClassificationSetting, error) {
	setting, err := s.GetSetting(ctx, workspaceID, storepb.SettingName_DATA_CLASSIFICATION)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get setting %v", storepb.SettingName_DATA_CLASSIFICATION)
	}
	if setting == nil {
		return &storepb.DataClassificationSetting{}, nil
	}

	val, ok := setting.Value.(*storepb.DataClassificationSetting)
	if !ok {
		return nil, errors.Errorf("invalid setting value type for %s", storepb.SettingName_DATA_CLASSIFICATION)
	}
	return val, nil
}

func (s *Store) GetAISetting(ctx context.Context, workspaceID string) (*storepb.AISetting, error) {
	setting, err := s.GetSetting(ctx, workspaceID, storepb.SettingName_AI)
	if err != nil {
		return nil, err
	}
	if setting == nil {
		return &storepb.AISetting{}, nil
	}

	val, ok := setting.Value.(*storepb.AISetting)
	if !ok {
		return nil, errors.Errorf("invalid setting value type for %s", storepb.SettingName_AI)
	}
	return val, nil
}

// GetExportSetting gets the workspace's export destination credentials.
// Workspace creation does not seed this row, so a missing row returns an empty
// setting.
func (s *Store) GetExportSetting(ctx context.Context, workspaceID string) (*storepb.ExportSetting, error) {
	setting, err := s.GetSetting(ctx, workspaceID, storepb.SettingName_EXPORT)
	if err != nil {
		return nil, err
	}
	if setting == nil {
		return &storepb.ExportSetting{}, nil
	}
	val, ok := setting.Value.(*storepb.ExportSetting)
	if !ok {
		return nil, errors.Errorf("invalid setting value type for %s", storepb.SettingName_EXPORT)
	}
	return val, nil
}

func (s *Store) GetEnvironment(ctx context.Context, workspaceID string) (*storepb.EnvironmentSetting, error) {
	setting, err := s.GetSetting(ctx, workspaceID, storepb.SettingName_ENVIRONMENT)
	if err != nil {
		return nil, err
	}
	if setting == nil {
		return &storepb.EnvironmentSetting{}, nil
	}

	val, ok := setting.Value.(*storepb.EnvironmentSetting)
	if !ok {
		return nil, errors.Errorf("invalid setting value type for %s", storepb.SettingName_ENVIRONMENT)
	}
	return val, nil
}

// FindSettingMessage is the message for finding settings.
type FindSettingMessage struct {
	Workspace string
	Name      *storepb.SettingName
}

// GetSetting returns the setting by name, or nil if it has no row.
func (s *Store) GetSetting(ctx context.Context, workspace string, name storepb.SettingName) (*SettingMessage, error) {
	settings, err := s.ListSettings(ctx, &FindSettingMessage{Workspace: workspace, Name: &name})
	if err != nil {
		return nil, err
	}
	if len(settings) == 0 {
		return nil, nil
	}
	if len(settings) > 1 {
		return nil, errors.Errorf("found multiple settings: %v", name)
	}

	return settings[0], nil
}

// ListSettings returns a list of settings.
func (s *Store) ListSettings(ctx context.Context, find *FindSettingMessage) ([]*SettingMessage, error) {
	q := qb.Q().Space(`
		SELECT
			name,
			workspace,
			value
		FROM setting
		WHERE workspace = ?
	`, find.Workspace)

	if find.Name != nil {
		q.And("name = ?", find.Name.String())
	}
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var settingMessages []*SettingMessage
	for rows.Next() {
		var settingMessage SettingMessage
		var nameString string
		var valueString string
		if err := rows.Scan(
			&nameString,
			&settingMessage.Workspace,
			&valueString,
		); err != nil {
			return nil, err
		}
		value, ok := storepb.SettingName_value[nameString]
		if !ok {
			// A replica on a newer build writes setting names this enum does
			// not carry. Returning here would fail the list for every setting
			// this build does know.
			slog.Warn("skipping a setting row whose name this build does not know",
				slog.String("name", nameString), slog.String("workspace", settingMessage.Workspace))
			continue
		}
		settingMessage.Name = storepb.SettingName(value)

		msg, err := getSettingMessage(settingMessage.Name)
		if err != nil {
			return nil, err
		}
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(valueString), msg); err != nil {
			return nil, errors.Wrapf(errSettingValueInvalid, "failed to unmarshal setting %s: %v", settingMessage.Name, err)
		}
		settingMessage.Value = msg

		settingMessages = append(settingMessages, &settingMessage)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return settingMessages, nil
}

// UpdateSettingAtomic performs a row-locking read-modify-write of a setting:
// the current value is read under SELECT ... FOR UPDATE, apply transforms it,
// and the result is written back in the same transaction — so a concurrent
// write can never be silently reverted by a merge based on a stale read (the
// lost-update hazard of read-then-UpsertSetting). apply receives the value
// freshly unmarshaled from the locked row and may mutate it in place; an error
// from apply aborts the transaction with no write and is returned unwrapped so
// callers keep typed errors. After commit, postCommit (optional, for state this
// process derives from the setting) gets the row re-read under the publish
// mutex, so it always sees current truth regardless of the order in which
// updaters reach the mutex. apply must stay free of database reads:
// it runs while holding the transaction's pooled connection and the row
// lock, and a nested read wanting a second connection is the bounded-pool
// starvation cycle.
//
// A row this build cannot parse is refused: the only message this could hand
// apply is the zero value, and a merging apply would write that back — a
// caller that sets one field on current and returns it (RotateDirectorySyncToken)
// would erase everything else the row held.
func (s *Store) UpdateSettingAtomic(ctx context.Context, workspace string, name storepb.SettingName, apply func(current proto.Message) (proto.Message, error), postCommit func(current *SettingMessage)) (*SettingMessage, error) {
	return s.writeSettingAtomic(ctx, workspace, name, false, func(_ *sql.Tx, current proto.Message, _ bool) (proto.Message, error) {
		return apply(current)
	}, postCommit)
}

// UpsertSettingAtomic is UpdateSettingAtomic for a setting that workspace
// creation does not seed: a missing row is inserted with the zero value in the
// same transaction, so apply always merges onto the locked row. existed is
// false only when this call inserted the row; a caller that raced the insert
// waits for it to commit and gets the committed row with existed true.
func (s *Store) UpsertSettingAtomic(ctx context.Context, workspace string, name storepb.SettingName, apply func(current proto.Message, existed bool) (proto.Message, error), postCommit func(current *SettingMessage)) (*SettingMessage, error) {
	return s.writeSettingAtomic(ctx, workspace, name, true, func(_ *sql.Tx, current proto.Message, existed bool) (proto.Message, error) {
		return apply(current, existed)
	}, postCommit)
}

// writeSettingAtomic locks the row, asks apply for the value to store, and
// writes it in the same transaction. With insertMissing, a missing row is
// inserted first. apply may read through tx, which holds the row lock and the
// pooled connection; it must not open a second connection.
func (s *Store) writeSettingAtomic(ctx context.Context, workspace string, name storepb.SettingName, insertMissing bool, apply func(tx *sql.Tx, current proto.Message, existed bool) (proto.Message, error), postCommit func(current *SettingMessage)) (*SettingMessage, error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin transaction")
	}
	defer tx.Rollback()

	existed := true
	if insertMissing {
		q := qb.Q().Space(`
			INSERT INTO setting (name, workspace, value) VALUES (?, ?, '{}')
			ON CONFLICT (workspace, name) DO NOTHING
		`, name.String(), workspace)
		query, args, err := q.ToSQL()
		if err != nil {
			return nil, errors.Wrapf(err, "failed to build sql")
		}
		result, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to insert setting %s", name)
		}
		inserted, err := result.RowsAffected()
		if err != nil {
			return nil, errors.Wrapf(err, "failed to insert setting %s", name)
		}
		existed = inserted == 0
	}

	q := qb.Q().Space(`
		SELECT value FROM setting WHERE workspace = ? AND name = ? FOR UPDATE
	`, workspace, name.String())
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}
	var valueString string
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&valueString); err != nil {
		if err == sql.ErrNoRows {
			return nil, errors.Errorf("setting %s not found", name)
		}
		return nil, errors.Wrapf(err, "failed to lock setting %s", name)
	}
	current, err := getSettingMessage(name)
	if err != nil {
		return nil, err
	}
	if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(valueString), current); err != nil {
		return nil, errors.Wrapf(err, "failed to unmarshal setting %s", name)
	}
	value, err := apply(tx, current, existed)
	if err != nil {
		return nil, err
	}

	nextBytes, err := protojson.Marshal(value)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal setting value")
	}
	q = qb.Q().Space(`
		UPDATE setting SET value = ? WHERE workspace = ? AND name = ?
	`, string(nextBytes), workspace, name.String())
	query, args, err = q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return nil, errors.Wrapf(err, "failed to update setting %s", name)
	}
	// Commit BEFORE acquiring the publish mutex: commit returns the pooled
	// connection and releases the row lock, so waiting for the mutex never
	// holds pool resources (connection-holders never wait for the mutex, so
	// the mutex/pool wait graph stays acyclic). Ordering is preserved because
	// publishSetting re-reads the row under the mutex — whichever updater
	// publishes last still publishes current truth.
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit transaction")
	}
	s.publishSetting(ctx, workspace, name, postCommit)
	return &SettingMessage{Name: name, Workspace: workspace, Value: value}, nil
}

// publishSetting gives postCommit the current value of a setting after a
// committed write: it re-reads the row under settingPublishMu. It must be called
// with no transaction, row lock, or pooled connection held — the
// mutex-then-connection order here is what keeps the publish protocol
// deadlock-free against the bounded metadata pool.
func (s *Store) publishSetting(ctx context.Context, workspace string, name storepb.SettingName, postCommit func(current *SettingMessage)) {
	if postCommit == nil {
		return
	}
	s.settingPublishMu.Lock()
	defer s.settingPublishMu.Unlock()
	if s.settingPublishHookForTest != nil {
		s.settingPublishHookForTest()
	}
	// The write is already committed, so publication must not depend on the
	// caller still listening: re-read on a bounded context detached from
	// request cancellation. If the read still fails (database unreachable),
	// skip postCommit — derived state heals on the next successful publication
	// of this setting (postCommit callbacks must therefore reconcile from the
	// fresh value unconditionally, not only for fields their request touched).
	publishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	fresh, err := s.GetSetting(publishCtx, workspace, name)
	if err != nil || fresh == nil {
		return
	}
	postCommit(fresh)
}

// UpsertSetting upserts the setting by name.
func (s *Store) UpsertSetting(ctx context.Context, update *SettingMessage) (*SettingMessage, error) {
	valueBytes, err := protojson.Marshal(update.Value)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal setting value")
	}

	q := qb.Q().Space(`
		INSERT INTO setting (name, workspace, value)
		VALUES (?, ?, ?)
		ON CONFLICT (name, workspace) DO UPDATE SET value = EXCLUDED.value
		RETURNING name, workspace, value
	`, update.Name.String(), update.Workspace, string(valueBytes))

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	var setting SettingMessage
	var nameString string
	var valueString string
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(
		&nameString,
		&setting.Workspace,
		&valueString,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, &common.Error{Code: common.NotFound, Err: errors.Errorf("setting not found: %s", update.Name)}
		}
		return nil, err
	}
	value, ok := storepb.SettingName_value[nameString]
	if !ok {
		return nil, errors.Errorf("invalid setting name string: %s", nameString)
	}
	setting.Name = storepb.SettingName(value)

	msg, err := getSettingMessage(setting.Name)
	if err != nil {
		return nil, err
	}
	if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(valueString), msg); err != nil {
		return nil, err
	}
	setting.Value = msg
	return &setting, nil
}

// GetMCPSettings reads the workspace's stored MCP setting.
//
// Returns nil with any error; no caller may act on partially resolved settings.
//
// Existing workspaces without an MCP row retain the previous READ_WRITE
// behavior. Workspace creation persists READ_ONLY for new workspaces. A present
// row whose payload the store protocol cannot decode remains an error.
func (s *Store) GetMCPSettings(ctx context.Context, workspace string) (*storepb.MCPSetting, error) {
	stored, err := s.GetSetting(ctx, workspace, storepb.SettingName_MCP)
	if err != nil {
		return nil, err
	}
	if stored == nil {
		return &storepb.MCPSetting{
			Capability: storepb.MCPSetting_READ_WRITE,
		}, nil
	}
	setting, ok := stored.Value.(*storepb.MCPSetting)
	if !ok {
		return nil, errors.Errorf("invalid setting value type for %s", storepb.SettingName_MCP)
	}
	return setting, nil
}
