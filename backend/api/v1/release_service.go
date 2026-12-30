package v1

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	celast "github.com/google/cel-go/common/ast"
	celoperators "github.com/google/cel-go/common/operators"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/dbfactory"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/ai"
	"github.com/bytebase/bytebase/backend/store"
)

type ReleaseService struct {
	v1connect.UnimplementedReleaseServiceHandler
	store         *store.Store
	dbFactory     *dbfactory.DBFactory
	usageRecorder ai.UsageRecorder
}

func NewReleaseService(
	store *store.Store,
	dbFactory *dbfactory.DBFactory,
	usageRecorder ai.UsageRecorder,
) *ReleaseService {
	return &ReleaseService{
		store:         store,
		dbFactory:     dbFactory,
		usageRecorder: usageRecorder,
	}
}

func (s *ReleaseService) CreateRelease(ctx context.Context, req *v1pb.CreateReleaseRequest) (*v1pb.Release, error) {
	if req.Release == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "request.Release cannot be nil")
	}

	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "user not found")
	}

	projectID, err := common.GetProjectID(req.Parent)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get project id: %v", err).WithCause(err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &projectID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find project: %v", err).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %s not found", projectID)
	}

	sanitizedFiles, err := validateAndSanitizeReleaseFiles(req.Release.Files, req.Release.Type)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid release files: %v", err).WithCause(err)
	}
	var sheetsToCreate []*store.SheetMessage
	var referencedSheetSha256s []string
	for _, file := range sanitizedFiles {
		if file.Sheet == "" {
			// statement must be present due to validation in validateAndSanitizeReleaseFiles
			sheetsToCreate = append(sheetsToCreate, &store.SheetMessage{
				Statement: string(file.Statement),
			})
		} else {
			referencedSheetSha256s = append(referencedSheetSha256s, file.SheetSha256)
		}
	}

	// Referenced sheets must carry this project's ref. This is the only gate:
	// releases are immutable, so nothing rechecks the files after creation.
	// One batched ref check, no content read.
	if len(referencedSheetSha256s) > 0 {
		missing, err := s.store.MissingSheetsForProject(ctx, project.ResourceID, referencedSheetSha256s...)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to check sheets: %v", err).WithCause(err)
		}
		if len(missing) > 0 {
			return nil, connect.Errorf(connect.CodeNotFound, "sheet %q not found", common.FormatSheet(project.ResourceID, missing[0]))
		}
	}

	// Set defaults for release ID template and timezone if not provided.
	releaseIDTemplate := req.ReleaseIdTemplate
	if releaseIDTemplate == "" {
		releaseIDTemplate = "release_{date}-RC{iteration}"
	}
	releaseIDTimezone := req.ReleaseIdTimezone
	if releaseIDTimezone == "" {
		releaseIDTimezone = "UTC"
	}

	// Compute train from template and timezone. Rendering can reject the
	// template, so it runs before any write.
	train, err := renderTrain(releaseIDTemplate, releaseIDTimezone, time.Now())
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to render train: %v", err).WithCause(err)
	}

	// Create sheets for files that carried inline statements. The hashes were
	// already computed by validateAndSanitizeReleaseFiles; CreateSheets stamps
	// the same content hash and mints this project's refs.
	if len(sheetsToCreate) > 0 {
		if _, err := s.store.CreateSheets(ctx, project.ResourceID, sheetsToCreate...); err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to create sheets: %v", err).WithCause(err)
		}
	}

	releaseMessage := &store.ReleaseMessage{
		ProjectID: project.ResourceID,
		Train:     train,
		Category:  req.Release.Category,
		Payload: &storepb.ReleasePayload{
			VcsSource: convertReleaseVcsSource(req.Release.VcsSource),
			Type:      storepb.SchemaChangeType(req.Release.Type),
		},
	}

	// Every file's SheetSha256 is populated and project-scoped by now — ref
	// checked above or computed for a sheet created under this project — so
	// the payload builds from it directly.
	for _, f := range sanitizedFiles {
		releaseMessage.Payload.Files = append(releaseMessage.Payload.Files, &storepb.ReleasePayload_File{
			Path:        f.Path,
			SheetSha256: f.SheetSha256,
			Version:     f.Version,
		})
	}

	release, err := s.store.CreateRelease(ctx, releaseMessage, user.Email)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to create release: %v", err).WithCause(err)
	}

	converted := convertToRelease(release)
	return converted, nil
}

func (s *ReleaseService) GetRelease(ctx context.Context, req *v1pb.GetReleaseRequest) (*v1pb.Release, error) {
	projectID, releaseID, err := common.GetProjectReleaseID(req.Name)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get release id: %v", err).WithCause(err)
	}
	releaseMessage, err := s.store.GetRelease(ctx, &store.FindReleaseMessage{
		ProjectID: &projectID,
		ReleaseID: &releaseID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get release: %v", err).WithCause(err)
	}
	if releaseMessage == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "release %s not found in project %s", releaseID, projectID)
	}
	release := convertToRelease(releaseMessage)
	return release, nil
}

func (s *ReleaseService) ListReleases(ctx context.Context, req *v1pb.ListReleasesRequest) (*v1pb.ListReleasesResponse, error) {
	if req.PageSize < 0 {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "page size must be non-negative: %d", req.PageSize)
	}

	projectID, err := common.GetProjectID(req.Parent)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get project id: %v", err).WithCause(err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &projectID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find project: %v", err).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %s not found", projectID)
	}

	offset, err := parseLimitAndOffset(&pageSize{
		token:   req.PageToken,
		limit:   int(req.PageSize),
		maximum: 1000,
	})
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	releaseFind := &store.FindReleaseMessage{
		ProjectID:   &project.ResourceID,
		Limit:       &limitPlusOne,
		Offset:      &offset.offset,
		ShowDeleted: req.ShowDeleted,
	}

	// Parse filter for category
	if req.Filter != "" {
		category, err := parseCategoryFilter(req.Filter)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid filter: %v", err).WithCause(err)
		}
		if category != "" {
			releaseFind.Category = &category
		}
	}

	releaseMessages, err := s.store.ListReleases(ctx, releaseFind)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list releases: %v", err).WithCause(err)
	}

	var nextPageToken string
	if len(releaseMessages) == limitPlusOne {
		if nextPageToken, err = offset.getNextPageToken(); err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get next page token: %v", err).WithCause(err)
		}
		releaseMessages = releaseMessages[:offset.limit]
	}

	releases := convertToReleases(releaseMessages)
	return &v1pb.ListReleasesResponse{
		Releases:      releases,
		NextPageToken: nextPageToken,
	}, nil
}

func (*ReleaseService) UpdateRelease(_ context.Context, _ *v1pb.UpdateReleaseRequest) (*v1pb.Release, error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "update release is not supported, create a new release iteration instead")
}

func (s *ReleaseService) DeleteRelease(ctx context.Context, req *v1pb.DeleteReleaseRequest) (*emptypb.Empty, error) {
	projectID, releaseID, err := common.GetProjectReleaseID(req.Name)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get release id: %v", err).WithCause(err)
	}
	release, err := s.store.GetRelease(ctx, &store.FindReleaseMessage{
		ProjectID: &projectID,
		ReleaseID: &releaseID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get release: %v", err).WithCause(err)
	}
	if release == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "release %s not found in project %s", releaseID, projectID)
	}

	if _, err := s.store.UpdateRelease(ctx, &store.UpdateReleaseMessage{
		ProjectID: projectID,
		ReleaseID: releaseID,
		Deleted:   &deletePatch,
	}); err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to delete release: %v", err).WithCause(err)
	}
	return &emptypb.Empty{}, nil
}

func (s *ReleaseService) UndeleteRelease(ctx context.Context, req *v1pb.UndeleteReleaseRequest) (*v1pb.Release, error) {
	projectID, releaseID, err := common.GetProjectReleaseID(req.Name)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get release id: %v", err).WithCause(err)
	}
	release, err := s.store.GetRelease(ctx, &store.FindReleaseMessage{
		ProjectID:   &projectID,
		ReleaseID:   &releaseID,
		ShowDeleted: true,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get release: %v", err).WithCause(err)
	}
	if release == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "release %s not found in project %s", releaseID, projectID)
	}

	releaseMessage, err := s.store.UpdateRelease(ctx, &store.UpdateReleaseMessage{
		ProjectID: projectID,
		ReleaseID: releaseID,
		Deleted:   &undeletePatch,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to undelete release: %v", err).WithCause(err)
	}
	releaseConverted := convertToRelease(releaseMessage)
	return releaseConverted, nil
}

func convertToReleases(releases []*store.ReleaseMessage) []*v1pb.Release {
	var rs []*v1pb.Release
	for _, release := range releases {
		rs = append(rs, convertToRelease(release))
	}
	return rs
}

func convertToRelease(release *store.ReleaseMessage) *v1pb.Release {
	r := &v1pb.Release{
		Name:       common.FormatReleaseName(release.ProjectID, release.ReleaseID),
		Category:   release.Category,
		Creator:    common.FormatUserEmail(release.Creator),
		CreateTime: timestamppb.New(release.At),
		VcsSource:  convertToReleaseVcsSource(release.Payload.VcsSource),
		State:      convertDeletedToState(release.Deleted),
		Type:       v1pb.Release_Type(release.Payload.Type),
	}

	for _, f := range release.Payload.Files {
		r.Files = append(r.Files, &v1pb.Release_File{
			Path:        f.Path,
			Sheet:       common.FormatSheet(release.ProjectID, f.SheetSha256),
			SheetSha256: f.SheetSha256,
			Version:     f.Version,
		})
	}
	return r
}

func convertToReleaseVcsSource(vs *storepb.ReleasePayload_VCSSource) *v1pb.Release_VCSSource {
	if vs == nil {
		return nil
	}
	r := &v1pb.Release_VCSSource{
		VcsType:     v1pb.VCSType(vs.VcsType),
		Url:         vs.Url,
		CommitSha:   vs.CommitSha,
		Branch:      vs.Branch,
		CommitTitle: vs.CommitTitle,
		AuthorName:  vs.AuthorName,
		AuthorLogin: vs.AuthorLogin,
	}
	if pr := vs.PullRequest; pr != nil {
		r.PullRequest = &v1pb.Release_VCSSource_PullRequest{Url: pr.Url, Number: pr.Number, Title: pr.Title}
	}
	return r
}

func convertReleaseVcsSource(vs *v1pb.Release_VCSSource) *storepb.ReleasePayload_VCSSource {
	if vs == nil {
		return nil
	}
	r := &storepb.ReleasePayload_VCSSource{
		VcsType:     storepb.VCSType(vs.VcsType),
		Url:         vs.Url,
		CommitSha:   vs.CommitSha,
		Branch:      vs.Branch,
		CommitTitle: vs.CommitTitle,
		AuthorName:  vs.AuthorName,
		AuthorLogin: vs.AuthorLogin,
	}
	if pr := vs.PullRequest; pr != nil {
		r.PullRequest = &storepb.ReleasePayload_VCSSource_PullRequest{Url: pr.Url, Number: pr.Number, Title: pr.Title}
	}
	return r
}

// validateAndSanitizeReleaseFiles validates and sanitizes the release files
// inputs: each file has either a sheet or a statement, versions are unique for
// versioned releases, and files come back sorted by version. SheetSha256 is
// populated in place from the sheet name or computed from the statement.
//
// No store reads happen here. Callers enforce sheet scope themselves:
// CreateRelease checks the project's refs with MissingSheetsForProject before
// persisting; CheckRelease reads content through the project-scoped accessor.
func validateAndSanitizeReleaseFiles(files []*v1pb.Release_File, releaseType v1pb.Release_Type) ([]*v1pb.Release_File, error) {
	if len(files) == 0 {
		return nil, errors.Errorf("release files cannot be empty")
	}

	versionSet := map[string]struct{}{}

	for _, f := range files {
		switch {
		// Validate that either sheet or statement is provided
		// For DECLARATIVE releases, empty content is allowed (represents dropping all objects)
		case f.Sheet == "" && len(f.Statement) == 0:
			if releaseType != v1pb.Release_DECLARATIVE {
				return nil, errors.Errorf("either sheet or statement must be set for file %q", f.Path)
			}
			// For declarative releases with empty content, set empty statement and compute SHA256
			f.Statement = []byte{}
			h := sha256.Sum256(f.Statement)
			f.SheetSha256 = hex.EncodeToString(h[:])
		case f.Sheet != "" && len(f.Statement) > 0:
			return nil, errors.Errorf("cannot set both sheet and statement for file %q", f.Path)
		case f.Sheet != "":
			_, sheetSha256, err := common.GetProjectResourceIDSheetSha256(f.Sheet)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to get sheet SHA256 from %q", f.Sheet)
			}
			f.SheetSha256 = sheetSha256
		case len(f.Statement) > 0:
			// populate sheetSha256 from statement
			h := sha256.Sum256(f.Statement)
			f.SheetSha256 = hex.EncodeToString(h[:])
		default:
		}

		// Version validation for versioned releases only.
		// Declarative releases can have multiple files with the same version.
		if releaseType == v1pb.Release_VERSIONED {
			if _, ok := versionSet[f.Version]; ok {
				return nil, errors.Errorf("found duplicate version %q", f.Version)
			}
			versionSet[f.Version] = struct{}{}
		}
	}

	// Create files with additional parsed version data for sorting.
	type fileWithVersion struct {
		file    *v1pb.Release_File
		version []uint64
	}
	var filesWithVersions []fileWithVersion
	for _, f := range files {
		version, err := parseVersion(f.Version)
		if err != nil {
			return nil, err
		}
		filesWithVersions = append(filesWithVersions, fileWithVersion{
			file:    f,
			version: version,
		})
	}
	slices.SortStableFunc(filesWithVersions, func(a, b fileWithVersion) int {
		return slices.Compare(a.version, b.version)
	})

	return slices.Collect(func(yield func(*v1pb.Release_File) bool) {
		for _, f := range filesWithVersions {
			if !yield(f.file) {
				return
			}
		}
	}), nil
}

// parseVersion returns the dot-separated numbers of a release file or revision
// version, which slices.Compare orders.
func parseVersion(version string) ([]uint64, error) {
	var numbers []uint64
	for part := range strings.SplitSeq(version, ".") {
		n, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return nil, errors.Errorf("invalid version %q", version)
		}
		numbers = append(numbers, n)
	}
	return numbers, nil
}

func (s *ReleaseService) ListReleaseCategories(ctx context.Context, req *v1pb.ListReleaseCategoriesRequest) (*v1pb.ListReleaseCategoriesResponse, error) {
	projectID, err := common.GetProjectID(req.Parent)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get project id: %v", err).WithCause(err)
	}

	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &projectID})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find project: %v", err).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %s not found", projectID)
	}

	categories, err := s.store.ListReleaseCategories(ctx, project.ResourceID)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list release categories: %v", err).WithCause(err)
	}

	return &v1pb.ListReleaseCategoriesResponse{
		Categories: categories,
	}, nil
}

// parseCategoryFilter parses CEL filter expression and extracts the category value.
// Supports: category == "value"
func parseCategoryFilter(filter string) (string, error) {
	if filter == "" {
		return "", nil
	}

	ast, err := common.ParseCELFilter(filter)
	if err != nil {
		return "", err
	}

	category, err := extractCategoryFromExpr(ast.NativeRep().Expr())
	if err != nil {
		return "", errors.Wrap(err, "failed to extract category")
	}

	return category, nil
}

// extractCategoryFromExpr walks the CEL AST to extract the category value.
func extractCategoryFromExpr(expr celast.Expr) (string, error) {
	switch expr.Kind() {
	case celast.CallKind:
		call := expr.AsCall()
		functionName := call.FunctionName()

		// Handle: category == "value"
		if functionName == celoperators.Equals {
			variable, value := getVariableAndValueFromExpr(expr)
			if variable == "category" {
				if categoryValue, ok := value.(string); ok {
					return categoryValue, nil
				}
				return "", errors.Errorf("category value must be a string, got %T", value)
			}
			return "", errors.Errorf("unsupported filter variable: %s", variable)
		}

		return "", errors.Errorf("unsupported operator: %s (only '==' is supported)", functionName)

	default:
		return "", errors.Errorf("unsupported expression type")
	}
}

func renderTrain(template, timezone string, t time.Time) (string, error) {
	// Validate template
	if err := validateTemplate(template); err != nil {
		return "", err
	}

	// Validate timezone
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return "", errors.Wrapf(err, "invalid timezone: %s", timezone)
	}

	now := t.In(loc)

	train := template
	train = strings.ReplaceAll(train, "{date}", now.Format("20060102"))
	train = strings.ReplaceAll(train, "{time}", now.Format("1504"))
	train = strings.ReplaceAll(train, "{timestamp}", now.Format("20060102_1504"))
	train = strings.ReplaceAll(train, "{iteration}", "")

	return train, nil
}

func validateTemplate(template string) error {
	// Must contain {iteration}
	if !strings.Contains(template, "{iteration}") {
		return errors.New("template must contain {iteration} placeholder")
	}

	// {iteration} must be at the end of the template
	if !strings.HasSuffix(template, "{iteration}") {
		return errors.New("{iteration} must be at the end of the template")
	}

	// Must contain at least one time variable
	hasTimeVar := strings.Contains(template, "{date}") ||
		strings.Contains(template, "{time}") ||
		strings.Contains(template, "{timestamp}")
	if !hasTimeVar {
		return errors.New("template must contain at least one of: {date}, {time}, {timestamp}")
	}

	return nil
}
