package v1

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	celast "github.com/google/cel-go/common/ast"
	celoperators "github.com/google/cel-go/common/operators"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/enterprise"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

type ReleaseService struct {
	v1connect.UnimplementedReleaseServiceHandler
	store     *store.Store
	dbFactory *dbfactory.DBFactory
	license   *enterprise.LicenseService
}

func NewReleaseService(
	store *store.Store,
	dbFactory *dbfactory.DBFactory,
	licenseService *enterprise.LicenseService,
) *ReleaseService {
	return &ReleaseService{
		store:     store,
		dbFactory: dbFactory,
		license:   licenseService,
	}
}

func (s *ReleaseService) CreateRelease(ctx context.Context, req *connect.Request[v1pb.CreateReleaseRequest]) (*connect.Response[v1pb.Release], error) {
	if req.Msg.Release == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("request.Release cannot be nil"))
	}

	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("user not found"))
	}

	projectID, err := common.GetProjectID(req.Msg.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to get project id"))
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &projectID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to find project"))
	}
	if project == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %s not found", projectID))
	}

	sanitizedFiles, err := validateAndSanitizeReleaseFiles(req.Msg.Release.Files, req.Msg.Release.Type)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "invalid release files"))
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
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to check sheets"))
		}
		if len(missing) > 0 {
			return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("sheet %q not found", common.FormatSheet(project.ResourceID, missing[0])))
		}
	}

	// Set defaults for release ID template and timezone if not provided.
	releaseIDTemplate := req.Msg.ReleaseIdTemplate
	if releaseIDTemplate == "" {
		releaseIDTemplate = "release_{date}-RC{iteration}"
	}
	releaseIDTimezone := req.Msg.ReleaseIdTimezone
	if releaseIDTimezone == "" {
		releaseIDTimezone = "UTC"
	}

	// Compute train from template and timezone. Rendering can reject the
	// template, so it runs before any write.
	train, err := renderTrain(releaseIDTemplate, releaseIDTimezone, time.Now())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to render train"))
	}

	// Create sheets for files that carried inline statements. The hashes were
	// already computed by validateAndSanitizeReleaseFiles; CreateSheets stamps
	// the same content hash and mints this project's refs.
	if len(sheetsToCreate) > 0 {
		if _, err := s.store.CreateSheets(ctx, project.ResourceID, sheetsToCreate...); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to create sheets"))
		}
	}

	releaseMessage := &store.ReleaseMessage{
		ProjectID: project.ResourceID,
		Train:     train,
		Category:  req.Msg.Release.Category,
		Payload: &storepb.ReleasePayload{
			VcsSource: convertReleaseVcsSource(req.Msg.Release.VcsSource),
			Type:      storepb.SchemaChangeType(req.Msg.Release.Type),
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
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to create release"))
	}

	converted := convertToRelease(release)
	return connect.NewResponse(converted), nil
}

func (s *ReleaseService) GetRelease(ctx context.Context, req *connect.Request[v1pb.GetReleaseRequest]) (*connect.Response[v1pb.Release], error) {
	projectID, releaseID, err := common.GetProjectReleaseID(req.Msg.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to get release id"))
	}
	releaseMessage, err := s.store.GetRelease(ctx, &store.FindReleaseMessage{
		ProjectID: &projectID,
		ReleaseID: &releaseID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get release"))
	}
	if releaseMessage == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("release %s not found in project %s", releaseID, projectID))
	}
	release := convertToRelease(releaseMessage)
	return connect.NewResponse(release), nil
}

func (s *ReleaseService) ListReleases(ctx context.Context, req *connect.Request[v1pb.ListReleasesRequest]) (*connect.Response[v1pb.ListReleasesResponse], error) {
	if req.Msg.PageSize < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("page size must be non-negative: %d", req.Msg.PageSize))
	}

	projectID, err := common.GetProjectID(req.Msg.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to get project id"))
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &projectID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to find project"))
	}
	if project == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %s not found", projectID))
	}

	offset, err := parseLimitAndOffset(&pageSize{
		token:   req.Msg.PageToken,
		limit:   int(req.Msg.PageSize),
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
		ShowDeleted: req.Msg.ShowDeleted,
	}

	// Parse filter for category
	if req.Msg.Filter != "" {
		category, err := parseCategoryFilter(req.Msg.Filter)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "invalid filter"))
		}
		if category != "" {
			releaseFind.Category = &category
		}
	}

	releaseMessages, err := s.store.ListReleases(ctx, releaseFind)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to list releases"))
	}

	var nextPageToken string
	if len(releaseMessages) == limitPlusOne {
		if nextPageToken, err = offset.getNextPageToken(); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get next page token"))
		}
		releaseMessages = releaseMessages[:offset.limit]
	}

	releases := convertToReleases(releaseMessages)
	return connect.NewResponse(&v1pb.ListReleasesResponse{
		Releases:      releases,
		NextPageToken: nextPageToken,
	}), nil
}

func (*ReleaseService) UpdateRelease(_ context.Context, _ *connect.Request[v1pb.UpdateReleaseRequest]) (*connect.Response[v1pb.Release], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.Errorf("update release is not supported, create a new release iteration instead"))
}

func (s *ReleaseService) DeleteRelease(ctx context.Context, req *connect.Request[v1pb.DeleteReleaseRequest]) (*connect.Response[emptypb.Empty], error) {
	projectID, releaseID, err := common.GetProjectReleaseID(req.Msg.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to get release id"))
	}
	release, err := s.store.GetRelease(ctx, &store.FindReleaseMessage{
		ProjectID: &projectID,
		ReleaseID: &releaseID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get release"))
	}
	if release == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("release %s not found in project %s", releaseID, projectID))
	}

	if _, err := s.store.UpdateRelease(ctx, &store.UpdateReleaseMessage{
		ProjectID: projectID,
		ReleaseID: releaseID,
		Deleted:   &deletePatch,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to delete release"))
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}

func (s *ReleaseService) UndeleteRelease(ctx context.Context, req *connect.Request[v1pb.UndeleteReleaseRequest]) (*connect.Response[v1pb.Release], error) {
	projectID, releaseID, err := common.GetProjectReleaseID(req.Msg.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to get release id"))
	}
	release, err := s.store.GetRelease(ctx, &store.FindReleaseMessage{
		ProjectID:   &projectID,
		ReleaseID:   &releaseID,
		ShowDeleted: true,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get release"))
	}
	if release == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("release %s not found in project %s", releaseID, projectID))
	}

	releaseMessage, err := s.store.UpdateRelease(ctx, &store.UpdateReleaseMessage{
		ProjectID: projectID,
		ReleaseID: releaseID,
		Deleted:   &undeletePatch,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to undelete release"))
	}
	releaseConverted := convertToRelease(releaseMessage)
	return connect.NewResponse(releaseConverted), nil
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

func (s *ReleaseService) ListReleaseCategories(ctx context.Context, req *connect.Request[v1pb.ListReleaseCategoriesRequest]) (*connect.Response[v1pb.ListReleaseCategoriesResponse], error) {
	projectID, err := common.GetProjectID(req.Msg.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to get project id"))
	}

	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), ResourceID: &projectID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to find project"))
	}
	if project == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("project %s not found", projectID))
	}

	categories, err := s.store.ListReleaseCategories(ctx, project.ResourceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to list release categories"))
	}

	return connect.NewResponse(&v1pb.ListReleaseCategoriesResponse{
		Categories: categories,
	}), nil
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
