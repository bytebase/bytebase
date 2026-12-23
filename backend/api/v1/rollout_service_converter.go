package v1

import (
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	odriver "github.com/bytebase/omni/driver"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// formatEnvironmentFromStageID converts stage ID back to environment, handling the EmptyStageID placeholder.
func formatEnvironmentFromStageID(stageID string) string {
	if stageID == common.EmptyStageID {
		return ""
	}
	return stageID
}

func convertToTaskRuns(taskRuns []*store.TaskRunMessage) []*v1pb.TaskRun {
	var taskRunsV1 []*v1pb.TaskRun
	for _, taskRun := range taskRuns {
		taskRunsV1 = append(taskRunsV1, convertToTaskRun(taskRun))
	}
	return taskRunsV1
}

func convertToTaskRun(taskRun *store.TaskRunMessage) *v1pb.TaskRun {
	stageID := common.FormatStageID(taskRun.Environment)
	t := &v1pb.TaskRun{
		Name:       common.FormatTaskRun(taskRun.ProjectID, taskRun.PlanUID, stageID, taskRun.TaskUID, taskRun.ID),
		Creator:    common.FormatUserEmail(taskRun.CreatorEmail),
		CreateTime: timestamppb.New(taskRun.CreatedAt),
		UpdateTime: timestamppb.New(taskRun.UpdatedAt),
		Status:     convertToTaskRunStatus(taskRun.Status),
		Detail:     taskRun.ResultProto.Detail,
	}
	if taskRun.StartedAt != nil {
		t.StartTime = timestamppb.New(*taskRun.StartedAt)
	}
	if taskRun.RunAt != nil {
		t.RunTime = timestamppb.New(*taskRun.RunAt)
	}

	if taskRun.PayloadProto != nil && taskRun.PayloadProto.SchedulerInfo != nil {
		t.SchedulerInfo = convertToSchedulerInfo(taskRun.PayloadProto.SchedulerInfo)
	}

	t.HasPriorBackup = taskRun.ResultProto.HasPriorBackup

	return t
}

func convertToSchedulerInfo(si *storepb.SchedulerInfo) *v1pb.TaskRun_SchedulerInfo {
	if si == nil {
		return nil
	}

	return &v1pb.TaskRun_SchedulerInfo{
		ReportTime:   si.ReportTime,
		WaitingCause: convertToSchedulerInfoWaitingCause(si.WaitingCause),
	}
}

func convertToSchedulerInfoWaitingCause(c *storepb.SchedulerInfo_WaitingCause) *v1pb.TaskRun_SchedulerInfo_WaitingCause {
	if c == nil {
		return nil
	}
	switch cause := c.Cause.(type) {
	case *storepb.SchedulerInfo_WaitingCause_ParallelTasksLimit:
		return &v1pb.TaskRun_SchedulerInfo_WaitingCause{
			Cause: &v1pb.TaskRun_SchedulerInfo_WaitingCause_ParallelTasksLimit{
				ParallelTasksLimit: cause.ParallelTasksLimit,
			},
		}
	default:
		return nil
	}
}

func convertToTaskRunStatus(status storepb.TaskRun_Status) v1pb.TaskRun_Status {
	switch status {
	case storepb.TaskRun_STATUS_UNSPECIFIED:
		return v1pb.TaskRun_STATUS_UNSPECIFIED
	case storepb.TaskRun_PENDING:
		return v1pb.TaskRun_PENDING
	case storepb.TaskRun_AVAILABLE:
		return v1pb.TaskRun_AVAILABLE
	case storepb.TaskRun_RUNNING:
		return v1pb.TaskRun_RUNNING
	case storepb.TaskRun_DONE:
		return v1pb.TaskRun_DONE
	case storepb.TaskRun_FAILED:
		return v1pb.TaskRun_FAILED
	case storepb.TaskRun_CANCELED:
		return v1pb.TaskRun_CANCELED
	default:
		return v1pb.TaskRun_STATUS_UNSPECIFIED
	}
}

func convertToTaskRunLogPriorBackupDetail(priorBackupDetail *storepb.PriorBackupDetail) *v1pb.TaskRunLogEntry_PriorBackup_PriorBackupDetail {
	if priorBackupDetail == nil {
		return nil
	}
	convertTable := func(table *storepb.PriorBackupDetail_Item_Table) *v1pb.TaskRunLogEntry_PriorBackup_PriorBackupDetail_Item_Table {
		return &v1pb.TaskRunLogEntry_PriorBackup_PriorBackupDetail_Item_Table{
			Database: table.Database,
			Schema:   table.Schema,
			Table:    table.Table,
		}
	}

	items := []*v1pb.TaskRunLogEntry_PriorBackup_PriorBackupDetail_Item{}
	for _, item := range priorBackupDetail.Items {
		items = append(items, &v1pb.TaskRunLogEntry_PriorBackup_PriorBackupDetail_Item{
			SourceTable:   convertTable(item.SourceTable),
			TargetTable:   convertTable(item.TargetTable),
			StartPosition: convertToPosition(item.StartPosition),
			EndPosition:   convertToPosition(item.EndPosition),
		})
	}
	return &v1pb.TaskRunLogEntry_PriorBackup_PriorBackupDetail{
		Items: items,
	}
}

func convertToRollout(project *store.ProjectMessage, plan *store.PlanMessage, tasks []*store.TaskMessage, environmentOrderMap map[string]int) (*v1pb.Rollout, error) {
	// Calculate rollout times.
	// CreateTime: When the rollout/plan was created.
	// UpdateTime: Latest task update time (which reflects the latest task run update).
	createTime := plan.CreatedAt
	updateTime := plan.UpdatedAt
	for _, task := range tasks {
		// task.UpdatedAt is the updated_at of latest task run for this task.
		if task.UpdatedAt != nil && task.UpdatedAt.After(updateTime) {
			updateTime = *task.UpdatedAt
		}
	}

	rolloutV1 := &v1pb.Rollout{
		Name:       common.FormatRollout(project.ResourceID, plan.UID),
		Title:      plan.Name,
		Stages:     nil,
		CreateTime: timestamppb.New(createTime),
		UpdateTime: timestamppb.New(updateTime),
	}

	// Group tasks by environment.
	tasksByEnv := make(map[string][]*store.TaskMessage)
	for _, task := range tasks {
		tasksByEnv[task.Environment] = append(tasksByEnv[task.Environment], task)
	}

	// Collect environments that have tasks and are in the environment order map.
	var envs []string
	for env := range tasksByEnv {
		if _, exists := environmentOrderMap[env]; exists {
			envs = append(envs, env)
		}
	}
	// Sort environments by their order.
	slices.SortFunc(envs, func(a, b string) int {
		return environmentOrderMap[a] - environmentOrderMap[b]
	})

	// Create stages for known environments only.
	var stages []*v1pb.Stage
	for _, env := range envs {
		stageID := common.FormatStageID(env)
		envTasks := tasksByEnv[env]
		// Sort tasks by ID within each stage.
		slices.SortFunc(envTasks, func(a, b *store.TaskMessage) int {
			switch {
			case a.ID < b.ID:
				return -1
			case a.ID > b.ID:
				return 1
			default:
				return 0
			}
		})

		// Convert tasks to v1pb.Task.
		var v1Tasks []*v1pb.Task
		for _, task := range envTasks {
			v1Task, err := convertToTask(project, task)
			if err != nil {
				return nil, connect.Errorf(connect.CodeInternal, "failed to convert task: %v", err).WithCause(err)
			}
			v1Tasks = append(v1Tasks, v1Task)
		}

		stages = append(stages, &v1pb.Stage{
			Name:        common.FormatStage(project.ResourceID, plan.UID, stageID),
			Id:          stageID,
			Environment: common.FormatEnvironment(stageID),
			Tasks:       v1Tasks,
		})
	}

	rolloutV1.Stages = stages
	return rolloutV1, nil
}

func convertToTask(project *store.ProjectMessage, task *store.TaskMessage) (*v1pb.Task, error) {
	//exhaustive:enforce
	switch task.Type {
	case storepb.Task_DATABASE_CREATE:
		return convertToTaskFromDatabaseCreate(project, task)
	case storepb.Task_DATABASE_MIGRATE:
		// All DATABASE_MIGRATE tasks are treated as schema updates (DDL or GHOST)
		return convertToTaskFromSchemaUpdate(project, task)
	case storepb.Task_TASK_TYPE_UNSPECIFIED:
		return nil, errors.Errorf("task type %v is not supported", task.Type)
	default:
		return nil, errors.Errorf("task type %v is not supported", task.Type)
	}
}

func convertToTaskFromDatabaseCreate(project *store.ProjectMessage, task *store.TaskMessage) (*v1pb.Task, error) {
	stageID := common.FormatStageID(task.Environment)
	target, err := formatTaskInstanceTarget(project, task)
	if err != nil {
		return nil, err
	}
	v1pbTask := &v1pb.Task{
		Name:          common.FormatTask(project.ResourceID, task.PlanID, stageID, task.ID),
		SpecId:        task.Payload.GetSpecId(),
		Type:          convertToTaskType(task),
		Status:        convertToTaskStatus(task.LatestTaskRunStatus, task.Payload.GetSkipped()),
		SkippedReason: task.Payload.GetSkippedReason(),
		Target:        target,
		Payload: &v1pb.Task_DatabaseCreate_{
			DatabaseCreate: &v1pb.Task_DatabaseCreate{
				Sheet: common.FormatSheet(project.ResourceID, task.Payload.GetSheetSha256()),
			},
		},
	}
	if task.UpdatedAt != nil {
		v1pbTask.UpdateTime = timestamppb.New(*task.UpdatedAt)
	}
	if task.RunAt != nil {
		v1pbTask.RunTime = timestamppb.New(*task.RunAt)
	}
	setTaskSkipper(v1pbTask, task.Payload)
	return v1pbTask, nil
}

func convertToTaskFromSchemaUpdate(project *store.ProjectMessage, task *store.TaskMessage) (*v1pb.Task, error) {
	if task.DatabaseName == nil {
		return nil, errors.Errorf("schema update task database is nil")
	}

	stageID := common.FormatStageID(task.Environment)
	instanceTarget, err := formatTaskInstanceTarget(project, task)
	if err != nil {
		return nil, err
	}
	target := fmt.Sprintf("%s/%s%s", instanceTarget, common.DatabaseIDPrefix, *task.DatabaseName)

	// Build DatabaseUpdate payload
	databaseUpdate := &v1pb.Task_DatabaseUpdate{}

	// Set source: either sheet or release
	if releaseName := task.Payload.GetRelease(); releaseName != "" {
		databaseUpdate.Source = &v1pb.Task_DatabaseUpdate_Release{
			Release: releaseName,
		}
		databaseUpdate.ReleaseState = convertToTaskReleaseState(task.Payload.GetReleaseState())
	} else if sheetSha256 := task.Payload.GetSheetSha256(); sheetSha256 != "" {
		databaseUpdate.Source = &v1pb.Task_DatabaseUpdate_Sheet{
			Sheet: common.FormatSheet(project.ResourceID, sheetSha256),
		}
	}

	v1pbTask := &v1pb.Task{
		Name:          common.FormatTask(project.ResourceID, task.PlanID, stageID, task.ID),
		SpecId:        task.Payload.GetSpecId(),
		Type:          convertToTaskType(task),
		Status:        convertToTaskStatus(task.LatestTaskRunStatus, task.Payload.GetSkipped()),
		SkippedReason: task.Payload.GetSkippedReason(),
		Target:        target,
		Payload: &v1pb.Task_DatabaseUpdate_{
			DatabaseUpdate: databaseUpdate,
		},
	}
	if task.UpdatedAt != nil {
		v1pbTask.UpdateTime = timestamppb.New(*task.UpdatedAt)
	}
	if task.RunAt != nil {
		v1pbTask.RunTime = timestamppb.New(*task.RunAt)
	}
	setTaskSkipper(v1pbTask, task.Payload)
	return v1pbTask, nil
}

func formatTaskInstanceTarget(project *store.ProjectMessage, task *store.TaskMessage) (string, error) {
	if task.InstanceProjectID == nil {
		return common.FormatInstance(task.InstanceID), nil
	}
	if *task.InstanceProjectID != project.ResourceID {
		return "", errors.Errorf("task instance %q belongs to project %q, not %q", task.InstanceID, *task.InstanceProjectID, project.ResourceID)
	}
	return common.FormatProjectInstance(project.ResourceID, task.InstanceID), nil
}

func convertToTaskStatus(latestTaskRunStatus storepb.TaskRun_Status, skipped bool) v1pb.Task_Status {
	if skipped {
		return v1pb.Task_SKIPPED
	}
	switch latestTaskRunStatus {
	case storepb.TaskRun_NOT_STARTED:
		return v1pb.Task_NOT_STARTED
	case storepb.TaskRun_PENDING:
		return v1pb.Task_PENDING
	case storepb.TaskRun_AVAILABLE:
		return v1pb.Task_PENDING
	case storepb.TaskRun_RUNNING:
		return v1pb.Task_RUNNING
	case storepb.TaskRun_DONE:
		return v1pb.Task_DONE
	case storepb.TaskRun_FAILED:
		return v1pb.Task_FAILED
	case storepb.TaskRun_CANCELED:
		return v1pb.Task_CANCELED
	default:
		return v1pb.Task_STATUS_UNSPECIFIED
	}
}

func convertToTaskType(task *store.TaskMessage) v1pb.Task_Type {
	//exhaustive:enforce
	switch task.Type {
	case storepb.Task_DATABASE_CREATE:
		return v1pb.Task_DATABASE_CREATE
	case storepb.Task_DATABASE_MIGRATE:
		return v1pb.Task_DATABASE_MIGRATE
	case storepb.Task_TASK_TYPE_UNSPECIFIED:
		return v1pb.Task_TYPE_UNSPECIFIED
	default:
		return v1pb.Task_TYPE_UNSPECIFIED
	}
}

func convertToTaskRunLog(parent string, taskRun *store.TaskRunMessage, logs []*store.TaskRunLog) *v1pb.TaskRunLog {
	return &v1pb.TaskRunLog{
		Name:           fmt.Sprintf("%s/log", parent),
		Entries:        convertToTaskRunLogEntries(logs),
		CommandsPurged: taskRun.PayloadProto.GetCommandLogPurged(),
	}
}

func convertToTaskRunLogEntries(logs []*store.TaskRunLog) []*v1pb.TaskRunLogEntry {
	var entries []*v1pb.TaskRunLogEntry
	// task_run_log rows have no per-row sequence and can share a created_at
	// microsecond, so an end/response event may not directly follow its start
	// entry. Attach each one to the nearest entry of the matching type that is
	// still awaiting its end instead of requiring strict adjacency.
	unpaired := map[v1pb.TaskRunLogEntry_Type][]int{}
	push := func(t v1pb.TaskRunLogEntry_Type) {
		unpaired[t] = append(unpaired[t], len(entries)-1)
	}
	pop := func(t v1pb.TaskRunLogEntry_Type) *v1pb.TaskRunLogEntry {
		stack := unpaired[t]
		if len(stack) == 0 {
			return nil
		}
		i := stack[len(stack)-1]
		unpaired[t] = stack[:len(stack)-1]
		return entries[i]
	}
	for _, l := range logs {
		switch l.Payload.Type {
		case storepb.TaskRunLog_SCHEMA_DUMP_START:
			entries = append(entries, &v1pb.TaskRunLogEntry{
				Type:      v1pb.TaskRunLogEntry_SCHEMA_DUMP,
				LogTime:   timestamppb.New(l.T),
				ReplicaId: l.Payload.ReplicaId,
				SchemaDump: &v1pb.TaskRunLogEntry_SchemaDump{
					StartTime: timestamppb.New(l.T),
				},
			})
			push(v1pb.TaskRunLogEntry_SCHEMA_DUMP)

		case storepb.TaskRunLog_SCHEMA_DUMP_END:
			prev := pop(v1pb.TaskRunLogEntry_SCHEMA_DUMP)
			if prev == nil {
				continue
			}
			prev.SchemaDump.EndTime = timestamppb.New(l.T)
			prev.SchemaDump.Error = l.Payload.SchemaDumpEnd.Error

		case storepb.TaskRunLog_COMMAND_EXECUTE:
			entries = append(entries, &v1pb.TaskRunLogEntry{
				Type:      v1pb.TaskRunLogEntry_COMMAND_EXECUTE,
				LogTime:   timestamppb.New(l.T),
				ReplicaId: l.Payload.ReplicaId,
				CommandExecute: &v1pb.TaskRunLogEntry_CommandExecute{
					LogTime:           timestamppb.New(l.T),
					Range:             convertToRange(l.Payload.CommandExecute.Range),
					Statement:         l.Payload.CommandExecute.Statement,
					GroupedStatements: l.Payload.CommandExecute.GroupedStatements,
				},
			})
			push(v1pb.TaskRunLogEntry_COMMAND_EXECUTE)

		case storepb.TaskRunLog_COMMAND_RESPONSE:
			prev := pop(v1pb.TaskRunLogEntry_COMMAND_EXECUTE)
			if prev == nil {
				continue
			}
			prev.CommandExecute.Response = &v1pb.TaskRunLogEntry_CommandExecute_CommandResponse{
				LogTime:         timestamppb.New(l.T),
				Error:           l.Payload.CommandResponse.Error,
				AffectedRows:    l.Payload.CommandResponse.AffectedRows,
				AllAffectedRows: l.Payload.CommandResponse.AllAffectedRows,
			}

		case storepb.TaskRunLog_DATABASE_SYNC_START:
			entries = append(entries, &v1pb.TaskRunLogEntry{
				Type:      v1pb.TaskRunLogEntry_DATABASE_SYNC,
				LogTime:   timestamppb.New(l.T),
				ReplicaId: l.Payload.ReplicaId,
				DatabaseSync: &v1pb.TaskRunLogEntry_DatabaseSync{
					StartTime: timestamppb.New(l.T),
				},
			})
			push(v1pb.TaskRunLogEntry_DATABASE_SYNC)

		case storepb.TaskRunLog_DATABASE_SYNC_END:
			prev := pop(v1pb.TaskRunLogEntry_DATABASE_SYNC)
			if prev == nil {
				continue
			}
			prev.DatabaseSync.EndTime = timestamppb.New(l.T)
			prev.DatabaseSync.Error = l.Payload.DatabaseSyncEnd.Error

		case storepb.TaskRunLog_TRANSACTION_CONTROL:
			entries = append(entries, &v1pb.TaskRunLogEntry{
				Type:      v1pb.TaskRunLogEntry_TRANSACTION_CONTROL,
				LogTime:   timestamppb.New(l.T),
				ReplicaId: l.Payload.ReplicaId,
				TransactionControl: &v1pb.TaskRunLogEntry_TransactionControl{
					Type:  convertTaskRunLogTransactionControlType(l.Payload.TransactionControl.Type),
					Error: l.Payload.TransactionControl.Error,
				},
			})

		case storepb.TaskRunLog_PRIOR_BACKUP_START:
			entries = append(entries, &v1pb.TaskRunLogEntry{
				Type:      v1pb.TaskRunLogEntry_PRIOR_BACKUP,
				LogTime:   timestamppb.New(l.T),
				ReplicaId: l.Payload.ReplicaId,
				PriorBackup: &v1pb.TaskRunLogEntry_PriorBackup{
					StartTime: timestamppb.New(l.T),
				},
			})
			push(v1pb.TaskRunLogEntry_PRIOR_BACKUP)

		case storepb.TaskRunLog_PRIOR_BACKUP_END:
			prev := pop(v1pb.TaskRunLogEntry_PRIOR_BACKUP)
			if prev == nil {
				continue
			}
			prev.PriorBackup.EndTime = timestamppb.New(l.T)
			prev.PriorBackup.Error = l.Payload.PriorBackupEnd.Error
			prev.PriorBackup.PriorBackupDetail = convertToTaskRunLogPriorBackupDetail(l.Payload.PriorBackupEnd.PriorBackupDetail)

		case storepb.TaskRunLog_COMPUTE_DIFF_START:
			entries = append(entries, &v1pb.TaskRunLogEntry{
				Type:      v1pb.TaskRunLogEntry_COMPUTE_DIFF,
				LogTime:   timestamppb.New(l.T),
				ReplicaId: l.Payload.ReplicaId,
				ComputeDiff: &v1pb.TaskRunLogEntry_ComputeDiff{
					StartTime: timestamppb.New(l.T),
				},
			})
			push(v1pb.TaskRunLogEntry_COMPUTE_DIFF)

		case storepb.TaskRunLog_COMPUTE_DIFF_END:
			prev := pop(v1pb.TaskRunLogEntry_COMPUTE_DIFF)
			if prev == nil {
				continue
			}
			prev.ComputeDiff.EndTime = timestamppb.New(l.T)
			prev.ComputeDiff.Error = l.Payload.ComputeDiffEnd.Error

		case storepb.TaskRunLog_RETRY_INFO:
			entries = append(entries, &v1pb.TaskRunLogEntry{
				Type:      v1pb.TaskRunLogEntry_RETRY_INFO,
				LogTime:   timestamppb.New(l.T),
				ReplicaId: l.Payload.ReplicaId,
				RetryInfo: &v1pb.TaskRunLogEntry_RetryInfo{
					RetryCount:     l.Payload.RetryInfo.RetryCount,
					MaximumRetries: l.Payload.RetryInfo.MaximumRetries,
					Error:          l.Payload.RetryInfo.Error,
				},
			})

		case storepb.TaskRunLog_RELEASE_FILE_EXECUTE:
			entries = append(entries, &v1pb.TaskRunLogEntry{
				Type:      v1pb.TaskRunLogEntry_RELEASE_FILE_EXECUTE,
				LogTime:   timestamppb.New(l.T),
				ReplicaId: l.Payload.ReplicaId,
				ReleaseFileExecute: &v1pb.TaskRunLogEntry_ReleaseFileExecute{
					Version:  l.Payload.ReleaseFileExecute.Version,
					FilePath: l.Payload.ReleaseFileExecute.FilePath,
				},
			})

		case storepb.TaskRunLog_GHOST_MIGRATION_START:
			entries = append(entries, &v1pb.TaskRunLogEntry{
				Type:      v1pb.TaskRunLogEntry_GHOST_MIGRATION,
				LogTime:   timestamppb.New(l.T),
				ReplicaId: l.Payload.ReplicaId,
				GhostMigration: &v1pb.TaskRunLogEntry_GhostMigration{
					StartTime: timestamppb.New(l.T),
				},
			})
			push(v1pb.TaskRunLogEntry_GHOST_MIGRATION)

		case storepb.TaskRunLog_GHOST_MIGRATION_END:
			prev := pop(v1pb.TaskRunLogEntry_GHOST_MIGRATION)
			if prev == nil {
				continue
			}
			prev.GhostMigration.EndTime = timestamppb.New(l.T)
			prev.GhostMigration.Error = l.Payload.GhostMigrationEnd.Error
		default:
		}
	}

	return entries
}

func convertTaskRunLogTransactionControlType(t storepb.TaskRunLog_TransactionControl_Type) v1pb.TaskRunLogEntry_TransactionControl_Type {
	switch t {
	case storepb.TaskRunLog_TransactionControl_BEGIN:
		return v1pb.TaskRunLogEntry_TransactionControl_BEGIN
	case storepb.TaskRunLog_TransactionControl_COMMIT:
		return v1pb.TaskRunLogEntry_TransactionControl_COMMIT
	case storepb.TaskRunLog_TransactionControl_ROLLBACK:
		return v1pb.TaskRunLogEntry_TransactionControl_ROLLBACK
	default:
		return v1pb.TaskRunLogEntry_TransactionControl_TYPE_UNSPECIFIED
	}
}

func convertToRange(r *storepb.Range) *v1pb.Range {
	if r == nil {
		return nil
	}
	return &v1pb.Range{
		Start: r.Start,
		End:   r.End,
	}
}

func setTaskSkipper(v1pbTask *v1pb.Task, payload *storepb.Task) {
	if skipper := payload.GetSkipper(); skipper != "" {
		v1pbTask.Skipper = common.FormatUserEmail(skipper)
	}
	v1pbTask.SkipTime = payload.GetSkipTime()
}

func convertToTaskReleaseState(state *storepb.Task_ReleaseState) *v1pb.Task_ReleaseState {
	if state == nil {
		return nil
	}
	r := &v1pb.Task_ReleaseState{
		AppliedCount: state.AppliedCount,
		ComputeTime:  state.ComputeTime,
	}
	for _, pending := range state.PendingRanges {
		r.PendingRanges = append(r.PendingRanges, &v1pb.Task_ReleaseState_Range{Start: pending.Start, End: pending.End})
		r.PendingCount += pending.End - pending.Start
	}
	for _, deleted := range state.DeletedRevisions {
		v := &v1pb.Task_ReleaseState_DeletedRevision{
			Version:    deleted.Version,
			DeleteTime: deleted.DeleteTime,
		}
		if deleted.Deleter != "" {
			v.Deleter = common.FormatUserEmail(deleted.Deleter)
		}
		r.DeletedRevisions = append(r.DeletedRevisions, v)
	}
	return r
}

func convertToTaskRunSession(activity *odriver.Activity) *v1pb.TaskRunSession {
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
	return &v1pb.TaskRunSession{Session: &v1pb.TaskRunSession_Postgres_{Postgres: postgres}}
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
