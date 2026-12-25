package v1

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// RevisionService implements the revision service.
type RevisionService struct {
	v1connect.UnimplementedRevisionServiceHandler
	store *store.Store
}

// NewRevisionService creates a new RevisionService.
func NewRevisionService(store *store.Store) *RevisionService {
	return &RevisionService{
		store: store,
	}
}

func (s *RevisionService) ListRevisions(
	ctx context.Context,
	req *v1pb.ListRevisionsRequest,
) (*v1pb.ListRevisionsResponse, error) {
	request := req
	instance, database, err := getInstanceDatabaseMessage(ctx, s.store, request.Parent)
	if err != nil {
		return nil, err
	}

	offset, err := parseLimitAndOffset(&pageSize{
		token:   request.PageToken,
		limit:   int(request.PageSize),
		maximum: 1000,
	})
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	find := &store.FindRevisionMessage{
		InstanceID:   database.InstanceID,
		DatabaseName: &database.DatabaseName,
		Limit:        &limitPlusOne,
		Offset:       &offset.offset,
		ShowDeleted:  request.ShowDeleted,
	}

	revisions, err := s.store.ListRevisions(ctx, find)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find revisions: %v", err).WithCause(err)
	}

	var nextPageToken string
	if len(revisions) == limitPlusOne {
		if nextPageToken, err = offset.getNextPageToken(); err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get next page token: %v", err).WithCause(err)
		}
		revisions = revisions[:offset.limit]
	}

	converted := convertToRevisions(formatDatabaseResourceName(instance, database), revisions)

	return &v1pb.ListRevisionsResponse{
		Revisions:     converted,
		NextPageToken: nextPageToken,
	}, nil
}

func (s *RevisionService) GetRevision(
	ctx context.Context,
	req *v1pb.GetRevisionRequest,
) (*v1pb.Revision, error) {
	request := req
	parent, revisionID, err := getRevisionParentAndID(request.Name)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get revision ID from %v: %v", request.Name, err).WithCause(err)
	}
	instance, database, err := getInstanceDatabaseMessage(ctx, s.store, parent)
	if err != nil {
		return nil, err
	}

	revision, err := s.store.GetRevision(ctx, revisionID, database.InstanceID, database.DatabaseName)
	if err != nil {
		if common.ErrorCode(err) == common.NotFound {
			return nil, connect.Errorf(connect.CodeNotFound, "revision %v not found: %v", request.Name, err).WithCause(err)
		}
		return nil, connect.Errorf(connect.CodeInternal, "failed to get revision %v: %v", request.Name, err).WithCause(err)
	}
	converted := convertToRevision(formatDatabaseResourceName(instance, database), revision)
	return converted, nil
}

func (s *RevisionService) BatchCreateRevisions(
	ctx context.Context,
	req *v1pb.BatchCreateRevisionsRequest,
) (*v1pb.BatchCreateRevisionsResponse, error) {
	request := req
	instance, database, err := getInstanceDatabaseMessage(ctx, s.store, request.Parent)
	if err != nil {
		return nil, err
	}

	var revisions []*v1pb.Revision
	for _, r := range request.Requests {
		// Validate parent matches
		if r.Parent != request.Parent {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "request parent %q does not match batch parent %q", r.Parent, request.Parent)
		}
		revisions = append(revisions, r.Revision)
	}

	createdRevisions, err := s.createRevisions(ctx, formatDatabaseResourceName(instance, database), revisions, database)
	if err != nil {
		return nil, savedItems(ctx, err, len(createdRevisions), len(revisions))
	}

	return &v1pb.BatchCreateRevisionsResponse{
		Revisions: createdRevisions,
	}, nil
}

// createRevisions saves the revisions in one write, up to the first that is
// refused. It returns those it saved with the refusal.
func (s *RevisionService) createRevisions(
	ctx context.Context,
	parent string,
	revisions []*v1pb.Revision,
	database *store.DatabaseMessage,
) ([]*v1pb.Revision, error) {
	var sheetSha256s []string
	for _, revisionReq := range revisions {
		if revisionReq == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "request.Revision is not set")
		}
		// Validate the version format.
		if _, err := parseVersion(revisionReq.Version); err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to parse version %q: %v", revisionReq.Version, err).WithCause(err)
		}

		_, sha, err := common.GetProjectResourceIDSheetSha256(revisionReq.Sheet)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get sheet from %v: %v", revisionReq.Sheet, err).WithCause(err)
		}
		sheetSha256s = append(sheetSha256s, sha)
	}

	missing, err := s.store.MissingSheetsForProject(ctx, database.ProjectID, sheetSha256s...)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to check sheets: %v", err)
	}
	if len(missing) > 0 {
		return nil, connect.Errorf(connect.CodeNotFound, "sheet %q not found", common.FormatSheet(database.ProjectID, missing[0]))
	}

	references, err := s.loadRevisionReferences(ctx, revisions, database)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	var creates []*store.RevisionMessage
	var refusal error
	for i, revision := range revisions {
		if refusal = references.check(revision, database); refusal != nil {
			break
		}
		creates = append(creates, convertRevision(revision, database, sheetSha256s[i]))
	}
	if err := s.store.CreateRevisions(ctx, database.InstanceID, database.DatabaseName, creates...); err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to create revisions: %v", err).WithCause(err)
	}
	return convertToRevisions(parent, creates), refusal
}

// revisionReferences holds the task runs and releases of the database's project
// that a set of revisions names.
type revisionReferences struct {
	taskRuns map[int64]*store.TaskRunMessage
	releases map[string]*store.ReleaseMessage
}

func (s *RevisionService) loadRevisionReferences(ctx context.Context, revisions []*v1pb.Revision, database *store.DatabaseMessage) (*revisionReferences, error) {
	taskRunIDs, releaseIDs := []int64{}, []string{}
	for _, revision := range revisions {
		if _, _, _, _, taskRunID, err := common.GetProjectIDPlanIDStageIDTaskIDTaskRunID(revision.TaskRun); err == nil {
			taskRunIDs = append(taskRunIDs, taskRunID)
		}
		if _, releaseID, _, err := common.GetProjectReleaseIDFile(revision.File); err == nil {
			releaseIDs = append(releaseIDs, releaseID)
		}
	}
	references := &revisionReferences{
		taskRuns: map[int64]*store.TaskRunMessage{},
		releases: map[string]*store.ReleaseMessage{},
	}
	if len(taskRunIDs) > 0 {
		taskRuns, err := s.store.ListTaskRuns(ctx, &store.FindTaskRunMessage{
			Workspace: common.GetWorkspaceIDFromContext(ctx),
			ProjectID: database.ProjectID,
			UIDs:      &taskRunIDs,
		})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list task runs")
		}
		for _, taskRun := range taskRuns {
			references.taskRuns[taskRun.ID] = taskRun
		}
	}
	if len(releaseIDs) > 0 {
		releases, err := s.store.ListReleases(ctx, &store.FindReleaseMessage{ProjectID: &database.ProjectID, ReleaseIDs: releaseIDs})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list releases")
		}
		for _, release := range releases {
			references.releases[release.ReleaseID] = release
		}
	}
	return references, nil
}

// check validates the revision against the task run and the release file it names.
func (r *revisionReferences) check(revision *v1pb.Revision, database *store.DatabaseMessage) error {
	if revision.TaskRun != "" {
		projectID, planID, stageID, taskID, taskRunID, err := common.GetProjectIDPlanIDStageIDTaskIDTaskRunID(revision.TaskRun)
		if err != nil {
			return connect.Errorf(connect.CodeInvalidArgument, "failed to get taskRun from %q", revision.TaskRun)
		}
		if projectID != database.ProjectID {
			return connect.Errorf(connect.CodeNotFound, "taskRun %q not found", revision.TaskRun)
		}
		taskRun := r.taskRuns[taskRunID]
		if taskRun == nil {
			return connect.Errorf(connect.CodeNotFound, "taskRun %q not found", revision.TaskRun)
		}
		if taskRun.ProjectID != projectID ||
			taskRun.PlanUID != planID ||
			taskRun.Environment != formatEnvironmentFromStageID(stageID) ||
			taskRun.TaskUID != taskID {
			return connect.Errorf(connect.CodeNotFound, "taskRun %q not found", revision.TaskRun)
		}
	}

	if revision.Type == v1pb.Revision_TYPE_UNSPECIFIED {
		return connect.NewError(connect.CodeInvalidArgument, "revision.type cannot be TYPE_UNSPECIFIED")
	}

	if (revision.Release == "") != (revision.File == "") {
		return connect.NewError(connect.CodeInvalidArgument, "revision.release and revision.file must be set or unset")
	}
	if revision.Release != "" && revision.File != "" {
		if !strings.HasPrefix(revision.File, revision.Release) {
			return connect.Errorf(connect.CodeInvalidArgument, "file %q is not in release %q", revision.File, revision.Release)
		}
		projectID, releaseID, fileID, err := common.GetProjectReleaseIDFile(revision.File)
		if err != nil {
			return connect.Errorf(connect.CodeInvalidArgument, "failed to get release and file from %q", revision.File)
		}
		if projectID != database.ProjectID {
			return connect.Errorf(connect.CodeNotFound, "release %q not found", revision.Release)
		}
		release := r.releases[releaseID]
		if release == nil {
			return connect.Errorf(connect.CodeNotFound, "release %q not found", revision.Release)
		}
		foundFile := false
		for _, f := range release.Payload.Files {
			if f.Path == fileID {
				foundFile = true
				fileSheet := common.FormatSheet(release.ProjectID, f.SheetSha256)
				if fileSheet != revision.Sheet {
					// Do not echo fileSheet: it embeds the real hash and would
					// turn this validation into a hash oracle.
					return connect.Errorf(connect.CodeInvalidArgument, "the sheet in file %q is different from revision.sheet %q", fileID, revision.Sheet)
				}
				break
			}
		}
		if !foundFile {
			return connect.Errorf(connect.CodeInvalidArgument, "file %q not found in release %q", fileID, revision.Release)
		}
	}
	return nil
}

func (s *RevisionService) DeleteRevision(
	ctx context.Context,
	req *v1pb.DeleteRevisionRequest,
) (*emptypb.Empty, error) {
	request := req
	parent, revisionID, err := getRevisionParentAndID(request.Name)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to parse %v: %v", request.Name, err).WithCause(err)
	}
	_, database, err := getInstanceDatabaseMessage(ctx, s.store, parent)
	if err != nil {
		return nil, err
	}
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "user not found")
	}
	if err := s.store.DeleteRevision(ctx, revisionID, database.InstanceID, database.DatabaseName, user.Email); err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to delete revision %v: %v", request.Name, err).WithCause(err)
	}
	return &emptypb.Empty{}, nil
}

func getRevisionParentAndID(name string) (string, string, error) {
	if projectID, instanceID, databaseName, revisionID, err := common.GetProjectIDInstanceDatabaseRevisionID(name); err == nil {
		return common.FormatProjectDatabase(projectID, instanceID, databaseName), revisionID, nil
	}
	instanceID, databaseName, revisionID, err := common.GetInstanceDatabaseRevisionID(name)
	if err != nil {
		return "", "", err
	}
	return common.FormatDatabase(instanceID, databaseName), revisionID, nil
}

func convertToRevisions(parent string, revisions []*store.RevisionMessage) []*v1pb.Revision {
	var rs []*v1pb.Revision
	for _, revision := range revisions {
		r := convertToRevision(parent, revision)
		rs = append(rs, r)
	}
	return rs
}

func convertToRevision(parent string, revision *store.RevisionMessage) *v1pb.Revision {
	taskRunName := revision.Payload.TaskRun
	file := revision.Payload.File
	if file != "" && revision.Payload.Release != "" {
		file = common.FormatReleaseFile(revision.Payload.Release, file)
	}
	// The sheet is named under the authoring project stamped in the payload,
	// which may differ from the database's current project after a transfer —
	// never under the current project, where the name would 404. A revision
	// with no stamp (pre-migration provenance that did not corroborate)
	// carries no sheet name.
	sheetName := ""
	if projectID := revision.Payload.GetProject(); projectID != "" {
		sheetName = common.FormatSheet(projectID, revision.Payload.SheetSha256)
	}
	r := &v1pb.Revision{
		Name:        fmt.Sprintf("%s/%s%s", parent, common.RevisionNamePrefix, revision.ResourceID),
		Release:     revision.Payload.Release,
		CreateTime:  timestamppb.New(revision.CreatedAt),
		Sheet:       sheetName,
		SheetSha256: revision.Payload.SheetSha256,
		Version:     revision.Version,
		File:        file,
		TaskRun:     taskRunName,
		Type:        convertToRevisionType(revision.Payload.Type),
	}

	if revision.Deleter != nil {
		r.Deleter = common.FormatUserEmail(*revision.Deleter)
	}
	if revision.DeletedAt != nil {
		r.DeleteTime = timestamppb.New(*revision.DeletedAt)
	}

	return r
}

func convertToRevisionType(t storepb.SchemaChangeType) v1pb.Revision_Type {
	//exhaustive:enforce
	switch t {
	case storepb.SchemaChangeType_SCHEMA_CHANGE_TYPE_UNSPECIFIED:
		return v1pb.Revision_TYPE_UNSPECIFIED
	case storepb.SchemaChangeType_VERSIONED:
		return v1pb.Revision_VERSIONED
	case storepb.SchemaChangeType_DECLARATIVE:
		return v1pb.Revision_DECLARATIVE
	default:
		return v1pb.Revision_TYPE_UNSPECIFIED
	}
}

func convertRevision(revision *v1pb.Revision, database *store.DatabaseMessage, sheetSha256 string) *store.RevisionMessage {
	file := revision.File
	if file != "" {
		_, _, fileID, err := common.GetProjectReleaseIDFile(file)
		if err == nil {
			file = fileID
		}
	}
	r := &store.RevisionMessage{
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
		Version:      revision.Version,
		Payload: &storepb.RevisionPayload{
			Release:     revision.Release,
			File:        file,
			SheetSha256: sheetSha256,
			TaskRun:     revision.TaskRun,
			Type:        convertRevisionType(revision.Type),
			// The authoring project, stamped by the server: validation above
			// checked the sheet is readable by this project. History follows
			// the database on transfer; this stamp is what keeps the
			// statement's sheet name pointing at the project that ran it.
			Project: database.ProjectID,
		},
	}
	return r
}

func convertRevisionType(t v1pb.Revision_Type) storepb.SchemaChangeType {
	//exhaustive:enforce
	switch t {
	case v1pb.Revision_TYPE_UNSPECIFIED:
		return storepb.SchemaChangeType_SCHEMA_CHANGE_TYPE_UNSPECIFIED
	case v1pb.Revision_VERSIONED:
		return storepb.SchemaChangeType_VERSIONED
	case v1pb.Revision_DECLARATIVE:
		return storepb.SchemaChangeType_DECLARATIVE
	default:
		return storepb.SchemaChangeType_SCHEMA_CHANGE_TYPE_UNSPECIFIED
	}
}
