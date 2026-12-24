package v1

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/alexmullins/zip"
	"github.com/pkg/errors"
	"google.golang.org/genproto/googleapis/rpc/errdetails"

	omnianalysis "github.com/bytebase/omni/analysis"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/export"
	"github.com/bytebase/bytebase/backend/component/query"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/sharepoint"
	"github.com/bytebase/bytebase/backend/store"
)

// exportDestinationInput holds the state an export's destination is decided on.
// The SharePoint fields are read only for the SharePoint destination.
type exportDestinationInput struct {
	destination              v1pb.ExportDestination
	password                 string
	sharePointFeatureEnabled bool
	destinationURL           string
	sharePointSetting        *storepb.SharePointSetting
}

// decideExportDestination returns DOWNLOAD or SHAREPOINT. The workspace's
// disable_download is applied by the SQL Editor UI only.
func decideExportDestination(in exportDestinationInput) (v1pb.ExportDestination, error) {
	destination := in.destination
	if destination == v1pb.ExportDestination_EXPORT_DESTINATION_UNSPECIFIED {
		destination = v1pb.ExportDestination_DOWNLOAD
	}
	switch destination {
	case v1pb.ExportDestination_DOWNLOAD:
		return v1pb.ExportDestination_DOWNLOAD, nil
	case v1pb.ExportDestination_SHAREPOINT:
	default:
		return 0, connect.Errorf(connect.CodeInvalidArgument, "unsupported export destination %v", destination)
	}
	if !in.sharePointFeatureEnabled {
		return 0, connect.Errorf(connect.CodePermissionDenied, "SharePoint export requires the %s feature", v1pb.PlanFeature_FEATURE_SHAREPOINT_EXPORT)
	}
	if in.password != "" {
		return 0, connect.NewError(connect.CodeInvalidArgument, "password applies only to download")
	}
	if in.destinationURL == "" {
		return 0, sharePointExportError(connect.CodeFailedPrecondition, errors.New("the project has no SharePoint export destination"), sharePointReasonNotConfigured, "")
	}
	setting := in.sharePointSetting
	if setting.GetTenantId() == "" || setting.GetClientId() == "" || setting.GetClientSecret() == "" {
		return 0, sharePointExportError(connect.CodeFailedPrecondition, errors.New("SharePoint is not configured in workspace settings"), sharePointReasonNotConfigured, "")
	}
	return v1pb.ExportDestination_SHAREPOINT, nil
}

// The ErrorInfo reasons of SharePoint export errors, which the SQL Editor
// explains to the user. Metadata "folder", when present, names the export
// folder where some files may already exist.
const (
	sharePointErrorDomain                = "bytebase.com"
	sharePointReasonNotConfigured        = "SHAREPOINT_NOT_CONFIGURED"
	sharePointReasonCredentialRejected   = "SHAREPOINT_CREDENTIAL_REJECTED"
	sharePointReasonDestinationNotFound  = "SHAREPOINT_DESTINATION_NOT_FOUND"
	sharePointReasonDestinationNotFolder = "SHAREPOINT_DESTINATION_NOT_FOLDER"
	sharePointReasonStorageFull          = "SHAREPOINT_STORAGE_FULL"
	sharePointReasonUploadUnconfirmed    = "SHAREPOINT_UPLOAD_UNCONFIRMED"
	sharePointReasonRequestFailed        = "SHAREPOINT_REQUEST_FAILED"
)

func sharePointExportError(code connect.Code, err error, reason, folder string) *connect.Error {
	connectErr := connect.NewError(code, err.Error()).WithCause(err)
	info := &errdetails.ErrorInfo{Reason: reason, Domain: sharePointErrorDomain}
	if folder != "" {
		info.Metadata = map[string]string{"folder": folder}
	}
	if detail, detailErr := connectproto.NewErrorDetail(info); detailErr == nil {
		connectErr = connectErr.WithDetail(detail)
	}
	return connectErr
}

func sharePointErrorReason(err error) string {
	switch {
	case errors.Is(err, sharepoint.ErrUnconfirmed):
		return sharePointReasonUploadUnconfirmed
	case errors.Is(err, sharepoint.ErrCredential):
		return sharePointReasonCredentialRejected
	case errors.Is(err, sharepoint.ErrNotFoundOrNoAccess):
		return sharePointReasonDestinationNotFound
	case errors.Is(err, sharepoint.ErrNotFolder):
		return sharePointReasonDestinationNotFolder
	case errors.Is(err, sharepoint.ErrStorageFull):
		return sharePointReasonStorageFull
	default:
		return sharePointReasonRequestFailed
	}
}

// sharePointExportTarget is the destination an export captured when it started.
type sharePointExportTarget struct {
	client   sharepoint.Client
	location *sharepoint.Location
}

// prepareExportDestination decides the destination and, for SharePoint,
// resolves the project's destination so the export captures it before running
// the query.
func (s *SQLService) prepareExportDestination(ctx context.Context, request *v1pb.ExportRequest, database *store.DatabaseMessage) (*sharePointExportTarget, error) {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	in := exportDestinationInput{
		destination: request.GetDestination(),
		password:    request.GetPassword(),
	}
	if in.destination == v1pb.ExportDestination_SHAREPOINT {
		policy, err := s.licenseService.FeaturePolicy(ctx, workspaceID)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable.Error()).WithCause(enterprise.ErrPolicyUnavailable)
		}
		in.sharePointFeatureEnabled = policy.HasFeature(v1pb.PlanFeature_FEATURE_SHAREPOINT_EXPORT)
		project, err := s.store.GetProject(ctx, &store.FindProjectMessage{Workspace: workspaceID, ResourceID: &database.ProjectID})
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get project %q: %v", database.ProjectID, err).WithCause(err)
		}
		if project == nil {
			return nil, connect.Errorf(connect.CodeNotFound, "project %q not found", database.ProjectID)
		}
		in.destinationURL = project.Setting.GetExportSetting().GetSharepoint().GetUrl()
		exportSetting, err := s.store.GetExportSetting(ctx, workspaceID)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get export setting: %v", err).WithCause(err)
		}
		in.sharePointSetting = exportSetting.GetSharepoint()
	}

	destination, err := decideExportDestination(in)
	if err != nil {
		return nil, err
	}
	if destination != v1pb.ExportDestination_SHAREPOINT {
		return nil, nil
	}
	return resolveSharePointExportTarget(ctx, s.sharePointClientFactory(), in.sharePointSetting, in.destinationURL)
}

func (s *SQLService) sharePointClientFactory() func(sharepoint.Config) (sharepoint.Client, error) {
	if s.newSharePointClient != nil {
		return s.newSharePointClient
	}
	return sharepoint.NewClient
}

func resolveSharePointExportTarget(ctx context.Context, newClient func(sharepoint.Config) (sharepoint.Client, error), setting *storepb.SharePointSetting, destinationURL string) (*sharePointExportTarget, error) {
	client, err := newClient(sharepoint.Config{
		TenantID:     setting.GetTenantId(),
		ClientID:     setting.GetClientId(),
		ClientSecret: setting.GetClientSecret(),
	})
	if err != nil {
		reason := sharePointReasonNotConfigured
		if errors.Is(err, sharepoint.ErrCredential) {
			reason = sharePointReasonCredentialRejected
		}
		return nil, sharePointExportError(connect.CodeFailedPrecondition, errors.Wrap(err, "invalid SharePoint configuration"), reason, "")
	}
	location, err := client.ResolveRecent(ctx, destinationURL)
	if err != nil {
		reason := sharePointErrorReason(err)
		if reason == sharePointReasonRequestFailed {
			return nil, sharePointExportError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the SharePoint export destination"), reason, "")
		}
		return nil, sharePointExportError(connect.CodeFailedPrecondition, err, reason, "")
	}
	return &sharePointExportTarget{client: client, location: location}, nil
}

// uploadSharePointExport uploads files into folderName under the captured
// destination and returns the folder's web URL. A failure may leave some files
// uploaded, so every error names the folder.
func uploadSharePointExport(ctx context.Context, target *sharePointExportTarget, folderName string, files []sharepoint.File) (string, error) {
	folder, err := target.client.Upload(ctx, target.location, folderName, files)
	if err == nil {
		return folder.WebURL, nil
	}
	reason := sharePointErrorReason(err)
	if reason == sharePointReasonUploadUnconfirmed {
		return "", sharePointExportError(connect.CodeUnavailable, errors.Errorf("the upload to SharePoint could not be confirmed; files may exist in folder %q", folderName), reason, folderName)
	}
	filesMayRemainIn := folderName
	if errors.Is(err, sharepoint.ErrNothingUploaded) {
		filesMayRemainIn = ""
		err = errors.Wrap(err, "the upload to SharePoint failed; nothing was uploaded")
	} else {
		err = errors.Wrapf(err, "the upload to SharePoint failed; some files may already exist in folder %q", folderName)
	}
	if errors.Is(err, context.Canceled) {
		return "", connect.NewError(connect.CodeCanceled, err.Error()).WithCause(err)
	}
	code := connect.CodeFailedPrecondition
	if reason == sharePointReasonRequestFailed {
		code = connect.CodeInternal
	}
	return "", sharePointExportError(code, err, reason, filesMayRemainIn)
}

const (
	sharePointFolderComponentMaxLength = 64
	sharePointFolderNameMaxLength      = 200
)

// sharePointExportFolderName names the per-export folder. SharePoint attributes
// files to the application, so the name carries the exporter.
func sharePointExportFolderName(exportTime time.Time, exporterEmail, databaseName, exportID string) string {
	name := strings.Join([]string{
		exportTime.UTC().Format("20060102T150405Z"),
		sanitizeSharePointName(exporterEmail, sharePointFolderComponentMaxLength),
		sanitizeSharePointName(databaseName, sharePointFolderComponentMaxLength),
		exportID,
	}, "-")
	return sanitizeSharePointName(name, sharePointFolderNameMaxLength)
}

// sanitizeSharePointName replaces characters SharePoint rejects in file and
// folder names, trims the leading and trailing spaces and dots it rejects, and
// caps the length in runes.
func sanitizeSharePointName(name string, maxLength int) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || strings.ContainsRune("\"*:<>?/\\|#%", r) {
			return '_'
		}
		return r
	}, name)
	name = strings.Trim(name, " .")
	if runes := []rune(name); len(runes) > maxLength {
		name = strings.TrimRight(string(runes[:maxLength]), " .")
	}
	return name
}

func newExportID() (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", errors.Wrap(err, "failed to generate export ID")
	}
	return hex.EncodeToString(b), nil
}

type exportEncoderFactory struct {
	ctx          context.Context
	stores       *store.Store
	instance     *store.InstanceMessage
	database     *store.DatabaseMessage
	request      *v1pb.ExportRequest
	sqlResources []omnianalysis.ColumnResource
	sqlLoaded    bool
}

func (f *exportEncoderFactory) newEncoder(w io.Writer) (export.RowEncoder, error) {
	switch f.request.Format {
	case v1pb.ExportFormat_CSV:
		return export.NewCSVEncoder(w), nil
	case v1pb.ExportFormat_JSON:
		return export.NewJSONEncoder(w), nil
	case v1pb.ExportFormat_SQL:
		if !f.sqlLoaded {
			resources, err := export.GetResources(f.ctx, f.stores, f.instance, f.database.DatabaseName, f.request.Statement)
			if err != nil {
				return nil, errors.Wrap(err, "failed to extract resource list")
			}
			f.sqlResources = resources
			f.sqlLoaded = true
		}
		return export.NewSQLEncoder(w, f.instance.Metadata.GetEngine(), f.database.DatabaseName, f.sqlResources)
	case v1pb.ExportFormat_XLSX:
		return export.NewXLSXEncoder(w), nil
	default:
		return nil, errors.Errorf("unsupported export format: %s", f.request.Format.String())
	}
}

type spoolStatementSink struct {
	encoders       *exportEncoderFactory
	format         v1pb.ExportFormat
	tempDir        string
	spoolOptionsFn func(format v1pb.ExportFormat, tempDir string, remainingLogicalBytes int64) export.SpoolOptions

	memoryBudget         *export.MemoryBudget
	maxTotalLogicalBytes int64
	usedLogicalBytes     int64
	spools               []*export.FramedSpool
	files                []sharepoint.File
}

func newSpoolStatementSink(
	encoders *exportEncoderFactory,
	format v1pb.ExportFormat,
	tempDir string,
	spoolOptionsFn func(format v1pb.ExportFormat, tempDir string, remainingLogicalBytes int64) export.SpoolOptions,
) *spoolStatementSink {
	maxTotal := int64(export.MaxSharePointExportBytes)
	var memBudget *export.MemoryBudget
	if spoolOptionsFn != nil {
		probe := spoolOptionsFn(format, tempDir, maxTotal)
		if probe.MaxLogicalBytes > 0 {
			maxTotal = probe.MaxLogicalBytes
		}
		switch {
		case probe.MemoryBudget != nil:
			memBudget = probe.MemoryBudget
		case probe.MaxMemoryBytes < 0:
			memBudget = export.NewMemoryBudget(0)
		case probe.MaxMemoryBytes > 0:
			memBudget = export.NewMemoryBudget(probe.MaxMemoryBytes)
		default:
			memBudget = export.NewMemoryBudget(export.DefaultSpoolMemoryBytes)
		}
	}
	if memBudget == nil {
		memBudget = export.NewMemoryBudget(export.DefaultSpoolMemoryBytes)
	}
	return &spoolStatementSink{
		encoders:             encoders,
		format:               format,
		tempDir:              tempDir,
		spoolOptionsFn:       spoolOptionsFn,
		memoryBudget:         memBudget,
		maxTotalLogicalBytes: maxTotal,
	}
}

func (s *spoolStatementSink) BeginStatement(index int, statement string, columns []string) (query.RowConsumer, error) {
	remaining := s.maxTotalLogicalBytes - s.usedLogicalBytes
	if remaining <= 0 {
		return nil, errors.Wrapf(export.ErrExportLimitExceeded, "exceeds %d-byte export limit", s.maxTotalLogicalBytes)
	}
	var opts export.SpoolOptions
	if s.spoolOptionsFn != nil {
		opts = s.spoolOptionsFn(s.format, s.tempDir, remaining)
		if opts.MaxLogicalBytes <= 0 || opts.MaxLogicalBytes > remaining {
			opts.MaxLogicalBytes = remaining
		}
		if opts.MemoryBudget == nil {
			opts.MemoryBudget = s.memoryBudget
		}
	} else {
		opts = export.SpoolOptions{
			TempDir:            s.tempDir,
			DisableCompression: s.format == v1pb.ExportFormat_XLSX,
			MemoryBudget:       s.memoryBudget,
			MaxLogicalBytes:    remaining,
		}
	}
	spool := export.NewFramedSpool(opts)
	s.spools = append(s.spools, spool)

	enc, err := s.encoders.newEncoder(spool)
	if err != nil {
		return nil, err
	}
	if err := enc.WriteHeader(columns); err != nil {
		return nil, errors.Wrap(err, "failed to write formatted result")
	}
	return &spoolRowConsumer{
		sink:      s,
		index:     index,
		statement: statement,
		spool:     spool,
		enc:       enc,
	}, nil
}

func (s *spoolStatementSink) closeAll() {
	for _, spool := range s.spools {
		_ = spool.Close()
	}
	s.spools = nil
}

type spoolRowConsumer struct {
	sink      *spoolStatementSink
	index     int
	statement string
	spool     *export.FramedSpool
	enc       export.RowEncoder
	closed    bool
}

func (c *spoolRowConsumer) ConsumeRow(values []*v1pb.RowValue) error {
	if err := c.enc.WriteRow(values); err != nil {
		return errors.Wrap(err, "failed to write formatted result")
	}
	return nil
}

func (c *spoolRowConsumer) Close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	if err := c.enc.Close(); err != nil {
		return errors.Wrap(err, "failed to write formatted result")
	}
	if err := c.spool.Finish(); err != nil {
		return errors.Wrap(err, "failed to finalize export spool")
	}
	c.sink.usedLogicalBytes += c.spool.Size()
	baseName := fmt.Sprintf("statement-%d", c.index+1)
	c.sink.files = append(c.sink.files,
		sharepoint.File{Name: baseName + ".sql", Content: []byte(c.statement)},
		sharepoint.File{
			Name:   fmt.Sprintf("%s.result.%s", baseName, strings.ToLower(c.sink.format.String())),
			Source: c.spool,
		},
	)
	return nil
}

type zipStatementSink struct {
	encoders       *exportEncoderFactory
	database       *store.DatabaseMessage
	format         v1pb.ExportFormat
	password       string
	buf            bytes.Buffer
	zipw           *zip.Writer
	statementCount int
}

func newZipStatementSink(encoders *exportEncoderFactory, database *store.DatabaseMessage, format v1pb.ExportFormat, password string) *zipStatementSink {
	s := &zipStatementSink{
		encoders: encoders,
		database: database,
		format:   format,
		password: password,
	}
	s.zipw = zip.NewWriter(&s.buf)
	return s
}

func (s *zipStatementSink) BeginStatement(index int, statement string, columns []string) (query.RowConsumer, error) {
	baseName := fmt.Sprintf("%s/%s/statement-%d", s.database.InstanceID, s.database.DatabaseName, index+1)
	if err := export.WriteZipEntry(s.zipw, baseName+".sql", []byte(statement), s.password); err != nil {
		return nil, err
	}
	resultName := fmt.Sprintf("%s.result.%s", baseName, strings.ToLower(s.format.String()))
	w, err := s.zipw.CreateHeader(export.CreateZipFileHeader(resultName, s.password))
	if err != nil {
		return nil, errors.Wrapf(err, "failed to create zip entry for %s", resultName)
	}
	enc, err := s.encoders.newEncoder(w)
	if err != nil {
		return nil, err
	}
	if err := enc.WriteHeader(columns); err != nil {
		return nil, errors.Wrap(err, "failed to write formatted result")
	}
	s.statementCount++
	return &zipRowConsumer{enc: enc}, nil
}

func (s *zipStatementSink) finish() ([]byte, error) {
	if err := s.zipw.Close(); err != nil {
		return nil, errors.Wrap(err, "failed to close zip writer")
	}
	return s.buf.Bytes(), nil
}

type zipRowConsumer struct {
	enc    export.RowEncoder
	closed bool
}

func (c *zipRowConsumer) ConsumeRow(values []*v1pb.RowValue) error {
	if err := c.enc.WriteRow(values); err != nil {
		return errors.Wrap(err, "failed to write formatted result")
	}
	return nil
}

func (c *zipRowConsumer) Close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	if err := c.enc.Close(); err != nil {
		return errors.Wrap(err, "failed to write formatted result")
	}
	return nil
}

// sendExport uploads the export's files to the captured SharePoint target.
func sendExport(ctx context.Context, target *sharePointExportTarget, user *store.UserMessage, database *store.DatabaseMessage, files []sharepoint.File, exportTime time.Time) (*v1pb.ExportResponse, error) {
	exportID, err := newExportID()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	folderName := sharePointExportFolderName(exportTime, user.Email, database.DatabaseName, exportID)
	uri, err := uploadSharePointExport(ctx, target, folderName, files)
	if err != nil {
		return nil, err
	}
	return &v1pb.ExportResponse{Uri: uri}, nil
}
