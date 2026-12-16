package v1

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/alexmullins/zip"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/component/export"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/sharepoint"
	"github.com/bytebase/bytebase/backend/runner/schemasync"
	"github.com/bytebase/bytebase/backend/store"
)

func TestDecideExportDestination(t *testing.T) {
	t.Parallel()
	configured := &storepb.SharePointSetting{TenantId: "tenant", ClientId: "client", ClientSecret: "secret"}
	sharePointReady := func(in exportDestinationInput) exportDestinationInput {
		in.destination = v1pb.ExportDestination_SHAREPOINT
		in.sharePointFeatureEnabled = true
		in.destinationURL = "https://contoso.sharepoint.com/sites/data/Exports"
		in.sharePointSetting = configured
		return in
	}
	for _, tc := range []struct {
		name       string
		in         exportDestinationInput
		want       v1pb.ExportDestination
		wantCode   connect.Code
		wantReason string
	}{
		{name: "unspecified is download", in: exportDestinationInput{}, want: v1pb.ExportDestination_DOWNLOAD},
		{name: "download", in: exportDestinationInput{destination: v1pb.ExportDestination_DOWNLOAD, password: "pw"}, want: v1pb.ExportDestination_DOWNLOAD},
		{name: "sharepoint", in: sharePointReady(exportDestinationInput{}), want: v1pb.ExportDestination_SHAREPOINT},
		{
			name: "sharepoint without the feature",
			in: func() exportDestinationInput {
				in := sharePointReady(exportDestinationInput{})
				in.sharePointFeatureEnabled = false
				return in
			}(),
			wantCode: connect.CodePermissionDenied,
		},
		{
			name: "sharepoint with password",
			in: func() exportDestinationInput {
				in := sharePointReady(exportDestinationInput{})
				in.password = "pw"
				return in
			}(),
			wantCode: connect.CodeInvalidArgument,
		},
		{
			name: "sharepoint without destination",
			in: func() exportDestinationInput {
				in := sharePointReady(exportDestinationInput{})
				in.destinationURL = ""
				return in
			}(),
			wantCode:   connect.CodeFailedPrecondition,
			wantReason: sharePointReasonNotConfigured,
		},
		{
			name: "sharepoint without credentials",
			in: func() exportDestinationInput {
				in := sharePointReady(exportDestinationInput{})
				in.sharePointSetting = nil
				return in
			}(),
			wantCode:   connect.CodeFailedPrecondition,
			wantReason: sharePointReasonNotConfigured,
		},
		{
			name: "sharepoint without client secret",
			in: func() exportDestinationInput {
				in := sharePointReady(exportDestinationInput{})
				in.sharePointSetting = &storepb.SharePointSetting{TenantId: "tenant", ClientId: "client"}
				return in
			}(),
			wantCode:   connect.CodeFailedPrecondition,
			wantReason: sharePointReasonNotConfigured,
		},
		{name: "unknown destination", in: exportDestinationInput{destination: v1pb.ExportDestination(99)}, wantCode: connect.CodeInvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := decideExportDestination(tc.in)
			if tc.wantCode != 0 {
				require.Equal(t, tc.wantCode, connect.CodeOf(err))
				requireSharePointErrorInfo(t, err, tc.wantReason, "")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestSanitizeSharePointName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		input     string
		maxLength int
		want      string
	}{
		{name: "plain", input: "alice@example.com", maxLength: 64, want: "alice@example.com"},
		{name: "reserved characters", input: "a\"b*c:d<e>f?g/h\\i|j#k%l", maxLength: 64, want: "a_b_c_d_e_f_g_h_i_j_k_l"},
		{name: "control characters", input: "a\tb\nc", maxLength: 64, want: "a_b_c"},
		{name: "leading and trailing spaces and dots", input: " ..db.. ", maxLength: 64, want: "db"},
		{name: "capped in runes", input: "数据库数据库", maxLength: 3, want: "数据库"},
		{name: "cap exposes trailing dot", input: "abc.def", maxLength: 4, want: "abc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, sanitizeSharePointName(tc.input, tc.maxLength))
		})
	}
}

func TestSharePointExportFolderName(t *testing.T) {
	t.Parallel()
	exportTime := time.Date(2026, 10, 22, 9, 5, 7, 0, time.FixedZone("CST", 8*60*60))
	require.Equal(t,
		"20261022T010507Z-alice@example.com-hr_prod-0a1b2c3d",
		sharePointExportFolderName(exportTime, "alice@example.com", "hr/prod", "0a1b2c3d"),
	)

	long := sharePointExportFolderName(exportTime, strings.Repeat("e", 300)+"@example.com", strings.Repeat("d", 300), "0a1b2c3d")
	require.LessOrEqual(t, len([]rune(long)), sharePointFolderNameMaxLength)
	require.True(t, strings.HasSuffix(long, "-0a1b2c3d"), long)

	id, err := newExportID()
	require.NoError(t, err)
	require.Regexp(t, regexp.MustCompile("^[0-9a-f]{8}$"), id)
}

// TestZipExportFilesMatchesStreamedZip compares zipStatementSink's direct-to-zip
// download output against a reference zip built from materialized files under
// <instance>/<database>/.
func TestZipExportFilesMatchesStreamedZip(t *testing.T) {
	t.Parallel()
	database := &store.DatabaseMessage{InstanceID: "prod-instance", DatabaseName: "hr"}
	var stmt1CSV strings.Builder
	stmt1CSV.WriteString("id,name\n")
	for i := range 2000 {
		if i > 0 {
			stmt1CSV.WriteByte('\n')
		}
		stmt1CSV.WriteString("1,\"alice\"\n2,\"bob\"")
	}
	oracleFiles := []sharepoint.File{
		{Name: "statement-1.sql", Content: []byte("SELECT id, name FROM employee")},
		{Name: "statement-1.result.csv", Content: []byte(stmt1CSV.String())},
		{Name: "statement-2.sql", Content: []byte("SELECT 1")},
		{Name: "statement-2.result.csv", Content: []byte("n\n1")},
	}
	for _, password := range []string{"", "secret"} {
		t.Run("password="+password, func(t *testing.T) {
			t.Parallel()
			encoders := &exportEncoderFactory{
				ctx:      context.Background(),
				database: database,
				request:  &v1pb.ExportRequest{Format: v1pb.ExportFormat_CSV},
			}
			sink := newZipStatementSink(encoders, database, v1pb.ExportFormat_CSV, password)

			c1, err := sink.BeginStatement(0, "SELECT id, name FROM employee", []string{"id", "name"})
			require.NoError(t, err)
			for range 2000 {
				require.NoError(t, c1.ConsumeRow([]*v1pb.RowValue{
					{Kind: &v1pb.RowValue_Int64Value{Int64Value: 1}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "alice"}},
				}))
				require.NoError(t, c1.ConsumeRow([]*v1pb.RowValue{
					{Kind: &v1pb.RowValue_Int64Value{Int64Value: 2}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "bob"}},
				}))
			}
			require.NoError(t, c1.Close())

			c2, err := sink.BeginStatement(1, "SELECT 1", []string{"n"})
			require.NoError(t, err)
			require.NoError(t, c2.ConsumeRow([]*v1pb.RowValue{{Kind: &v1pb.RowValue_Int64Value{Int64Value: 1}}}))
			require.NoError(t, c2.Close())

			got, err := sink.finish()
			require.NoError(t, err)
			want, err := zipExportFiles(database, oracleFiles, password)
			require.NoError(t, err)

			gotEntries, wantEntries := readZip(t, got, password), readZip(t, want, password)
			require.Equal(t, []string{
				"prod-instance/hr/statement-1.sql",
				"prod-instance/hr/statement-1.result.csv",
				"prod-instance/hr/statement-2.sql",
				"prod-instance/hr/statement-2.result.csv",
			}, zipEntryNames(gotEntries))
			require.Equal(t, wantEntries, gotEntries)
			if password == "" {
				require.Equal(t, len(want), len(got))
			}
		})
	}
}

// zipExportFiles is a test oracle packing materialized files under <instance>/<database>/.
func zipExportFiles(database *store.DatabaseMessage, files []sharepoint.File, password string) ([]byte, error) {
	var buf bytes.Buffer
	zipw := zip.NewWriter(&buf)
	for _, file := range files {
		name := fmt.Sprintf("%s/%s/%s", database.InstanceID, database.DatabaseName, file.Name)
		if err := export.WriteZipEntry(zipw, name, file.Content, password); err != nil {
			return nil, err
		}
	}
	if err := zipw.Close(); err != nil {
		return nil, errors.Wrap(err, "failed to close zip writer")
	}
	return buf.Bytes(), nil
}

type zipEntry struct {
	name             string
	method           uint16
	encrypted        bool
	crc32            uint32
	compressedSize   uint64
	uncompressedSize uint64
	content          []byte
}

func zipEntryNames(entries []zipEntry) []string {
	var names []string
	for _, e := range entries {
		names = append(names, e.name)
	}
	return names
}

func readZip(t *testing.T, content []byte, password string) []zipEntry {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	require.NoError(t, err)
	var entries []zipEntry
	for _, f := range r.File {
		if f.IsEncrypted() {
			f.SetPassword(password)
		}
		rc, err := f.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
		entries = append(entries, zipEntry{
			name:             f.Name,
			method:           f.Method,
			encrypted:        f.IsEncrypted(),
			crc32:            f.CRC32,
			compressedSize:   f.CompressedSize64,
			uncompressedSize: f.UncompressedSize64,
			content:          data,
		})
	}
	return entries
}

type exportSharePointClient struct {
	location   *sharepoint.Location
	resolveErr error
	uploadErr  error

	resolvedURL    string
	uploadedTo     *sharepoint.Location
	uploadedFolder string
	uploadedFiles  []sharepoint.File
}

func (c *exportSharePointClient) Resolve(_ context.Context, canonicalURL string) (*sharepoint.Location, error) {
	c.resolvedURL = canonicalURL
	if c.resolveErr != nil {
		return nil, c.resolveErr
	}
	return c.location, nil
}

func (c *exportSharePointClient) ResolveRecent(ctx context.Context, canonicalURL string) (*sharepoint.Location, error) {
	return c.Resolve(ctx, canonicalURL)
}

func (c *exportSharePointClient) Upload(_ context.Context, loc *sharepoint.Location, folderName string, files []sharepoint.File) (*sharepoint.Folder, error) {
	c.uploadedTo, c.uploadedFolder, c.uploadedFiles = loc, folderName, files
	if c.uploadErr != nil {
		return nil, c.uploadErr
	}
	return &sharepoint.Folder{Name: folderName, WebURL: loc.WebURL + "/" + folderName}, nil
}

func TestSharePointExportUploadsToCapturedTarget(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	client := &exportSharePointClient{location: &sharepoint.Location{DriveID: "drive", ItemID: "item", WebURL: "https://contoso.sharepoint.com/sites/data/Exports"}}
	var gotConfig sharepoint.Config
	newClient := func(cfg sharepoint.Config) (sharepoint.Client, error) {
		gotConfig = cfg
		return client, nil
	}
	setting := &storepb.SharePointSetting{TenantId: "tenant", ClientId: "client", ClientSecret: "secret"}
	target, err := resolveSharePointExportTarget(ctx, newClient, setting, "https://contoso.sharepoint.com/sites/data/Exports")
	require.NoError(t, err)
	require.Equal(t, sharepoint.Config{TenantID: "tenant", ClientID: "client", ClientSecret: "secret"}, gotConfig)
	require.Equal(t, "https://contoso.sharepoint.com/sites/data/Exports", client.resolvedURL)

	files := []sharepoint.File{
		{Name: "statement-1.sql", Content: []byte("SELECT 1")},
		{Name: "statement-1.result.csv", Content: []byte("1\n")},
	}
	user := &store.UserMessage{Email: "alice@example.com"}
	database := &store.DatabaseMessage{InstanceID: "prod", DatabaseName: "hr"}
	exportTime := time.Date(2026, 10, 22, 1, 5, 7, 0, time.UTC)
	resp, err := sendExport(ctx, target, user, database, files, exportTime)
	require.NoError(t, err)
	require.Empty(t, resp.Content)
	require.Equal(t, "https://contoso.sharepoint.com/sites/data/Exports/"+client.uploadedFolder, resp.Uri)
	require.Same(t, client.location, client.uploadedTo)
	require.Regexp(t, regexp.MustCompile("^20261022T010507Z-alice@example.com-hr-[0-9a-f]{8}$"), client.uploadedFolder)
	require.Equal(t, files, client.uploadedFiles)
}

// nothingUploadedError stands in for the SharePoint client's marking of an
// upload that failed before any file was uploaded.
type nothingUploadedError struct{ error }

func (e nothingUploadedError) Unwrap() error      { return e.error }
func (nothingUploadedError) Is(target error) bool { return target == sharepoint.ErrNothingUploaded }

// requireSharePointErrorInfo asserts err's ErrorInfo reason and folder, or that
// it has no ErrorInfo when wantReason is empty.
func requireSharePointErrorInfo(t *testing.T, err error, wantReason, wantFolder string) {
	t.Helper()
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	var infos []*errdetails.ErrorInfo
	for _, detail := range connectErr.Details() {
		value, valueErr := detail.Value()
		require.NoError(t, valueErr)
		if info, ok := value.(*errdetails.ErrorInfo); ok {
			infos = append(infos, info)
		}
	}
	if wantReason == "" {
		require.Empty(t, infos)
		return
	}
	require.Len(t, infos, 1)
	require.Equal(t, sharePointErrorDomain, infos[0].GetDomain())
	require.Equal(t, wantReason, infos[0].GetReason())
	require.Equal(t, wantFolder, infos[0].GetMetadata()["folder"])
}

func TestSharePointExportErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	setting := &storepb.SharePointSetting{TenantId: "tenant", ClientId: "client", ClientSecret: "secret"}
	const folder = "20261022T010507Z-alice@example.com-hr-0a1b2c3d"
	for _, tc := range []struct {
		name         string
		resolveErr   error
		uploadErr    error
		wantCode     connect.Code
		wantReason   string
		wantFolder   string
		wantInMsg    []string
		wantNotInMsg []string
	}{
		{name: "resolve not found", resolveErr: errors.Wrap(sharepoint.ErrNotFoundOrNoAccess, "graph"), wantCode: connect.CodeFailedPrecondition, wantReason: sharePointReasonDestinationNotFound},
		{name: "resolve credential", resolveErr: sharepoint.ErrCredential, wantCode: connect.CodeFailedPrecondition, wantReason: sharePointReasonCredentialRejected},
		{name: "resolve file", resolveErr: errors.Wrap(sharepoint.ErrNotFolder, "https://contoso.sharepoint.com/sites/data/Exports"), wantCode: connect.CodeFailedPrecondition, wantReason: sharePointReasonDestinationNotFolder},
		{name: "resolve other", resolveErr: errors.New("boom"), wantCode: connect.CodeInternal, wantReason: sharePointReasonRequestFailed},
		{name: "upload not found", uploadErr: sharepoint.ErrNotFoundOrNoAccess, wantCode: connect.CodeFailedPrecondition, wantReason: sharePointReasonDestinationNotFound, wantFolder: folder, wantInMsg: []string{"may already exist", folder}},
		{name: "folder not created", uploadErr: nothingUploadedError{sharepoint.ErrNotFoundOrNoAccess}, wantCode: connect.CodeFailedPrecondition, wantReason: sharePointReasonDestinationNotFound, wantInMsg: []string{"nothing was uploaded"}, wantNotInMsg: []string{"may already exist", folder}},
		{name: "upload credential", uploadErr: errors.Wrap(sharepoint.ErrCredential, "token"), wantCode: connect.CodeFailedPrecondition, wantReason: sharePointReasonCredentialRejected, wantFolder: folder, wantInMsg: []string{"may already exist", folder}},
		{name: "upload unconfirmed", uploadErr: errors.Wrap(sharepoint.ErrUnconfirmed, "upload"), wantCode: connect.CodeUnavailable, wantReason: sharePointReasonUploadUnconfirmed, wantFolder: folder, wantInMsg: []string{"could not be confirmed", folder}},
		{name: "storage full after some files", uploadErr: errors.Wrap(sharepoint.ErrStorageFull, "Microsoft Graph returned HTTP 507 quotaLimitReached"), wantCode: connect.CodeFailedPrecondition, wantReason: sharePointReasonStorageFull, wantFolder: folder, wantInMsg: []string{"may already exist", "quotaLimitReached", folder}},
		{name: "storage full before any file", uploadErr: nothingUploadedError{sharepoint.ErrStorageFull}, wantCode: connect.CodeFailedPrecondition, wantReason: sharePointReasonStorageFull, wantInMsg: []string{"nothing was uploaded"}, wantNotInMsg: []string{folder}},
		{name: "upload failed after some files", uploadErr: errors.New("upload statement-1.result.csv: 500 generalException"), wantCode: connect.CodeInternal, wantReason: sharePointReasonRequestFailed, wantFolder: folder, wantInMsg: []string{"the upload to SharePoint failed", "may already exist", "generalException", folder}},
		{name: "canceled after some files", uploadErr: context.Canceled, wantCode: connect.CodeCanceled, wantInMsg: []string{"may already exist", folder}},
		{name: "canceled before any file", uploadErr: nothingUploadedError{context.Canceled}, wantCode: connect.CodeCanceled, wantInMsg: []string{"nothing was uploaded"}, wantNotInMsg: []string{"may already exist"}},
		{name: "canceled with a file unconfirmed", uploadErr: errors.Wrap(sharepoint.ErrUnconfirmed, "file \"a.sql\""), wantCode: connect.CodeUnavailable, wantReason: sharePointReasonUploadUnconfirmed, wantFolder: folder, wantInMsg: []string{"could not be confirmed"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := &exportSharePointClient{location: &sharepoint.Location{WebURL: "https://contoso.sharepoint.com/sites/data/Exports"}, resolveErr: tc.resolveErr, uploadErr: tc.uploadErr}
			newClient := func(sharepoint.Config) (sharepoint.Client, error) { return client, nil }
			target, err := resolveSharePointExportTarget(ctx, newClient, setting, "https://contoso.sharepoint.com/sites/data/Exports")
			if tc.resolveErr != nil {
				require.Equal(t, tc.wantCode, connect.CodeOf(err))
				requireSharePointErrorInfo(t, err, tc.wantReason, "")
				return
			}
			require.NoError(t, err)
			_, err = uploadSharePointExport(ctx, target, folder, nil)
			require.Equal(t, tc.wantCode, connect.CodeOf(err))
			requireSharePointErrorInfo(t, err, tc.wantReason, tc.wantFolder)
			for _, want := range tc.wantInMsg {
				require.Contains(t, err.Error(), want)
			}
			for _, unwanted := range tc.wantNotInMsg {
				require.NotContains(t, err.Error(), unwanted)
			}
		})
	}
}

// newEnterpriseLicenseService returns a license service under which the
// default workspace holds a valid ENTERPRISE license.
func newEnterpriseLicenseService(ctx context.Context, t *testing.T, stores *store.Store) *enterprise.LicenseService {
	t.Helper()
	const workspaceID = "default"
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	privateKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(privateKey)})
	licenseService, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, false, string(privateKeyPEM))
	require.NoError(t, err)
	setLicenseServicePublicKey(t, licenseService, &privateKey.PublicKey)
	_, err = stores.UpsertSetting(ctx, &store.SettingMessage{Name: storepb.SettingName_SYSTEM, Workspace: workspaceID, Value: &storepb.SystemSetting{}})
	require.NoError(t, err)
	license, err := licenseService.CreateLicense(&enterprise.LicenseParams{Plan: v1pb.PlanType_ENTERPRISE.String(), Seats: 10, Instances: 10, WorkspaceID: workspaceID})
	require.NoError(t, err)
	require.NoError(t, licenseService.StoreLicense(ctx, workspaceID, license))
	require.NoError(t, licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_SHAREPOINT_EXPORT))
	return licenseService
}

const exportFixtureSharePointURL = "https://contoso.sharepoint.com/sites/data/Exports"

// newExportDestinationFixture seeds workspace SharePoint credentials and a
// project whose SharePoint folder is exportFixtureSharePointURL.
func newExportDestinationFixture(t *testing.T) (context.Context, *store.Store, *store.DatabaseMessage) {
	t.Helper()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	db, stores, _ := testcontainer.NewMetadataDB(t)
	projectSetting := &storepb.Project{
		ExportSetting: &storepb.Project_ExportSetting{Sharepoint: &storepb.Project_SharePointDestination{Url: exportFixtureSharePointURL}},
	}
	projectSettingJSON, err := protojson.Marshal(projectSetting)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `
    INSERT INTO workspace (resource_id) VALUES ('default');
    INSERT INTO setting (name, workspace, value)
    VALUES ('EXPORT', 'default', '{"sharepoint":{"tenantId":"tenant","clientId":"client","clientSecret":"secret"}}');`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO project (resource_id, workspace, name, setting) VALUES ('export-project', 'default', 'Export Project', $1)`, string(projectSettingJSON))
	require.NoError(t, err)
	return ctx, stores, &store.DatabaseMessage{ProjectID: "export-project", InstanceID: "prod", DatabaseName: "hr"}
}

func TestPrepareExportDestinationResolvesSharePoint(t *testing.T) {
	t.Parallel()
	ctx, stores, database := newExportDestinationFixture(t)
	licenseService := newEnterpriseLicenseService(ctx, t, stores)
	client := &exportSharePointClient{location: &sharepoint.Location{DriveID: "drive", ItemID: "item"}}
	service := &SQLService{store: stores, licenseService: licenseService, newSharePointClient: func(cfg sharepoint.Config) (sharepoint.Client, error) {
		require.Equal(t, sharepoint.Config{TenantID: "tenant", ClientID: "client", ClientSecret: "secret"}, cfg)
		return client, nil
	}}
	target, err := service.prepareExportDestination(ctx, &v1pb.ExportRequest{Destination: v1pb.ExportDestination_SHAREPOINT}, database)
	require.NoError(t, err)
	require.Same(t, client.location, target.location)
	require.Equal(t, exportFixtureSharePointURL, client.resolvedURL)
}

type streamingSharePointClient struct {
	location    *sharepoint.Location
	uploadCalls atomic.Int32
	resolveFn   func(ctx context.Context, canonicalURL string) (*sharepoint.Location, error)
	uploadFn    func(ctx context.Context, loc *sharepoint.Location, folderName string, files []sharepoint.File) (*sharepoint.Folder, error)
}

func (c *streamingSharePointClient) Resolve(ctx context.Context, canonicalURL string) (*sharepoint.Location, error) {
	if c.resolveFn != nil {
		return c.resolveFn(ctx, canonicalURL)
	}
	return c.location, nil
}

func (c *streamingSharePointClient) ResolveRecent(ctx context.Context, canonicalURL string) (*sharepoint.Location, error) {
	return c.Resolve(ctx, canonicalURL)
}

func (c *streamingSharePointClient) Upload(ctx context.Context, loc *sharepoint.Location, folderName string, files []sharepoint.File) (*sharepoint.Folder, error) {
	c.uploadCalls.Add(1)
	if c.uploadFn != nil {
		return c.uploadFn(ctx, loc, folderName, files)
	}
	return &sharepoint.Folder{Name: folderName, WebURL: loc.WebURL + "/" + folderName}, nil
}

func readSharePointFile(t *testing.T, f sharepoint.File) []byte {
	t.Helper()
	if f.Source == nil {
		return f.Content
	}
	data, err := io.ReadAll(io.NewSectionReader(f.Source, 0, f.Source.Size()))
	require.NoError(t, err)
	return data
}

type pgExportFixture struct {
	ctx       context.Context
	stores    *store.Store
	targetDB  *sql.DB
	dbName    string
	instance  *store.InstanceMessage
	database  *store.DatabaseMessage
	syncer    *schemasync.Syncer
	service   *SQLService
	spClient  *streamingSharePointClient
	dataDir   string
	exportRes string
}

func newPGExportFixture(t *testing.T) *pgExportFixture {
	t.Helper()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	ctx = context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: "exporter@example.com"})

	metaDB, stores, _ := testcontainer.NewMetadataDB(t)
	pgContainer := testcontainer.SharedPgContainer(t)
	dbName, targetDB := testcontainer.NewPgDatabase(t)

	projectSetting := &storepb.Project{
		ExportSetting: &storepb.Project_ExportSetting{
			Sharepoint: &storepb.Project_SharePointDestination{Url: exportFixtureSharePointURL},
		},
	}
	projectSettingJSON, err := protojson.Marshal(projectSetting)
	require.NoError(t, err)

	_, err = metaDB.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO principal (name, email, password_hash) VALUES ('exporter', 'exporter@example.com', 'unused');
		INSERT INTO setting (name, workspace, value)
		VALUES ('EXPORT', 'default', '{"sharepoint":{"tenantId":"tenant","clientId":"client","clientSecret":"secret"}}');`)
	require.NoError(t, err)
	_, err = metaDB.ExecContext(ctx,
		`INSERT INTO project (resource_id, workspace, name, setting) VALUES ('export-project', 'default', 'Export Project', $1)`,
		string(projectSettingJSON),
	)
	require.NoError(t, err)

	_, err = stores.CreateRole(ctx, &store.RoleMessage{
		ResourceID:  "exporter",
		Workspace:   "default",
		Name:        "exporter",
		Permissions: map[permission.Permission]bool{permission.SQLExport: true},
	})
	require.NoError(t, err)
	_, err = stores.PatchIamPolicy(ctx, "default", storepb.Policy_PROJECT, common.FormatProject("export-project"), func(policy *storepb.IamPolicy) error {
		policy.Bindings = append(policy.Bindings, &storepb.Binding{
			Role:    "roles/exporter",
			Members: []string{common.FormatUserEmail("exporter@example.com")},
		})
		return nil
	})
	require.NoError(t, err)

	_, err = stores.UpsertSetting(ctx, &store.SettingMessage{
		Name:      storepb.SettingName_WORKSPACE_PROFILE,
		Workspace: "default",
		Value:     &storepb.WorkspaceProfileSetting{},
	})
	require.NoError(t, err)

	licenseService := newEnterpriseLicenseService(ctx, t, stores)
	dbFactory := dbfactory.New(stores, licenseService)
	syncer := schemasync.NewSyncer(stores, dbFactory, licenseService, nil)
	iamManager, err := iam.NewManager(stores, licenseService, false)
	require.NoError(t, err)

	instance, err := stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "pg-export",
		Workspace:  "default",
		Metadata: &storepb.Instance{
			Engine:     storepb.Engine_POSTGRES,
			Activation: true,
			DataSources: []*storepb.DataSource{{
				Id:       "admin",
				Type:     storepb.DataSourceType_ADMIN,
				Host:     pgContainer.GetHost(),
				Port:     pgContainer.GetPort(),
				Username: "postgres",
				Password: "root-password",
			}},
		},
	})
	require.NoError(t, err)

	database, err := stores.UpsertDatabase(ctx, &store.DatabaseMessage{
		InstanceID:   instance.ResourceID,
		DatabaseName: dbName,
		ProjectID:    "export-project",
		Metadata:     &storepb.DatabaseMetadata{},
	})
	require.NoError(t, err)
	require.NoError(t, syncer.SyncDatabaseSchema(ctx, database))

	dataDir := t.TempDir()
	spClient := &streamingSharePointClient{
		location: &sharepoint.Location{DriveID: "drive-1", ItemID: "item-1", WebURL: exportFixtureSharePointURL},
	}
	service := NewSQLService(stores, syncer, dbFactory, licenseService, iamManager, nil, &config.Profile{DataDir: dataDir})
	service.newSharePointClient = func(sharepoint.Config) (sharepoint.Client, error) {
		return spClient, nil
	}

	return &pgExportFixture{
		ctx:       ctx,
		stores:    stores,
		targetDB:  targetDB,
		dbName:    dbName,
		instance:  instance,
		database:  database,
		syncer:    syncer,
		service:   service,
		spClient:  spClient,
		dataDir:   dataDir,
		exportRes: fmt.Sprintf("instances/%s/databases/%s", instance.ResourceID, dbName),
	}
}

func requireNoOrphanSpoolFiles(t *testing.T, dataDir string) {
	t.Helper()
	tmpDir := filepath.Join(dataDir, "tmp")
	entries, err := os.ReadDir(tmpDir)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	require.NoError(t, err)
	for _, entry := range entries {
		require.False(t, strings.HasPrefix(entry.Name(), "export-"), "unexpected leftover spool file %q", entry.Name())
	}
}

func TestExportSharePointDecouplesMaxResultSize(t *testing.T) {
	t.Parallel()
	f := newPGExportFixture(t)

	_, err := f.stores.UpsertSetting(f.ctx, &store.SettingMessage{
		Name:      storepb.SettingName_WORKSPACE_PROFILE,
		Workspace: "default",
		Value: &storepb.WorkspaceProfileSetting{
			SqlResultSize: 1024,
		},
	})
	require.NoError(t, err)

	const stmt = "SELECT g, repeat('a', 100) AS payload FROM generate_series(1, 50) g"

	_, err = f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:        f.exportRes,
		Statement:   stmt,
		Format:      v1pb.ExportFormat_CSV,
		Destination: v1pb.ExportDestination_DOWNLOAD,
	}))
	require.ErrorContains(t, err, "Output of query exceeds max allowed output size")

	var csvData []byte
	f.spClient.uploadFn = func(_ context.Context, loc *sharepoint.Location, folderName string, files []sharepoint.File) (*sharepoint.Folder, error) {
		require.Len(t, files, 2)
		require.Equal(t, "statement-1.sql", files[0].Name)
		require.Equal(t, "statement-1.result.csv", files[1].Name)
		csvData = readSharePointFile(t, files[1])
		return &sharepoint.Folder{Name: folderName, WebURL: loc.WebURL + "/" + folderName}, nil
	}

	resp, err := f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:        f.exportRes,
		Statement:   stmt,
		Format:      v1pb.ExportFormat_CSV,
		Destination: v1pb.ExportDestination_SHAREPOINT,
	}))
	require.NoError(t, err)
	require.NotEmpty(t, resp.Msg.Uri)
	lines := strings.Split(strings.TrimSpace(string(csvData)), "\n")
	require.Len(t, lines, 51, "header plus all 50 rows")
	requireNoOrphanSpoolFiles(t, f.dataDir)
}

func TestExportSharePointLimitZeroAndQueryDataPolicy(t *testing.T) {
	t.Parallel()
	f := newPGExportFixture(t)

	const stmt = "SELECT g FROM generate_series(1, 30) g"
	runCount := func(limit int32) int {
		var csvData []byte
		f.spClient.uploadFn = func(_ context.Context, loc *sharepoint.Location, folderName string, files []sharepoint.File) (*sharepoint.Folder, error) {
			csvData = readSharePointFile(t, files[1])
			return &sharepoint.Folder{Name: folderName, WebURL: loc.WebURL + "/" + folderName}, nil
		}
		_, err := f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
			Name:        f.exportRes,
			Statement:   stmt,
			Format:      v1pb.ExportFormat_CSV,
			Destination: v1pb.ExportDestination_SHAREPOINT,
			Limit:       limit,
		}))
		require.NoError(t, err)
		lines := strings.Split(strings.TrimSpace(string(csvData)), "\n")
		return len(lines) - 1
	}

	// Without a QueryDataPolicy row cap, limit=0 exports all rows.
	require.Equal(t, 30, runCount(0))

	// With QueryDataPolicy.maximum_result_rows configured, limit=0 is capped by policy.
	payload, err := protojson.Marshal(&storepb.QueryDataPolicy{MaximumResultRows: 12})
	require.NoError(t, err)
	_, err = f.stores.CreatePolicy(f.ctx, &store.PolicyMessage{
		Workspace:    "default",
		ResourceType: storepb.Policy_PROJECT,
		Resource:     common.FormatProject("export-project"),
		Type:         storepb.Policy_QUERY_DATA,
		Payload:      string(payload),
		Enforce:      true,
	})
	require.NoError(t, err)

	require.Equal(t, 12, runCount(0))
	require.Equal(t, 5, runCount(5))
}

func TestExportClosesDatabaseConnectionBeforeSharePointUpload(t *testing.T) {
	t.Parallel()
	f := newPGExportFixture(t)
	f.targetDB.SetMaxOpenConns(1)

	var checkedInUpload bool
	f.spClient.uploadFn = func(ctx context.Context, loc *sharepoint.Location, folderName string, files []sharepoint.File) (*sharepoint.Folder, error) {
		require.Len(t, files, 2)
		// Wait briefly inside Upload (while Upload is still in flight) for PostgreSQL
		// to clear the terminated backend from pg_stat_activity; if Export held the
		// driver open during Upload, count would stay >= 1 until timeout.
		require.Eventually(t, func() bool {
			var otherSessions int
			err := f.targetDB.QueryRowContext(ctx,
				`SELECT count(*) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()`,
				f.dbName,
			).Scan(&otherSessions)
			return err == nil && otherSessions == 0
		}, 3*time.Second, 20*time.Millisecond, "database session must be closed before SharePoint upload begins")
		checkedInUpload = true
		return &sharepoint.Folder{Name: folderName, WebURL: loc.WebURL + "/" + folderName}, nil
	}

	_, err := f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:        f.exportRes,
		Statement:   "SELECT g FROM generate_series(1, 20) g",
		Format:      v1pb.ExportFormat_CSV,
		Destination: v1pb.ExportDestination_SHAREPOINT,
	}))
	require.NoError(t, err)
	require.True(t, checkedInUpload)
}

func TestExportSpoolLimitReturnsResourceExhaustedAndCleansTempFiles(t *testing.T) {
	t.Parallel()

	t.Run("logical byte limit exceeded after disk spill", func(t *testing.T) {
		t.Parallel()
		f := newPGExportFixture(t)
		f.service.exportSpoolOptions = func(_ v1pb.ExportFormat, tempDir string, _ int64) export.SpoolOptions {
			return export.SpoolOptions{
				TempDir:              tempDir,
				FrameSize:            1024,
				MaxMemoryBytes:       256,
				MaxLogicalBytes:      4096,
				FreeDiskReserveBytes: -1,
			}
		}

		_, err := f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
			Name:        f.exportRes,
			Statement:   "SELECT g, repeat('x', 200) FROM generate_series(1, 200) g",
			Format:      v1pb.ExportFormat_CSV,
			Destination: v1pb.ExportDestination_SHAREPOINT,
		}))
		require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
		require.Zero(t, f.spClient.uploadCalls.Load(), "SharePoint upload must not run when spool limit is exceeded")
		requireNoOrphanSpoolFiles(t, f.dataDir)
	})

	t.Run("disk budget exhausted", func(t *testing.T) {
		t.Parallel()
		f := newPGExportFixture(t)
		budget := export.NewDiskBudget(512)
		f.service.exportSpoolOptions = func(_ v1pb.ExportFormat, tempDir string, _ int64) export.SpoolOptions {
			return export.SpoolOptions{
				TempDir:              tempDir,
				DisableCompression:   true,
				FrameSize:            1024,
				MaxMemoryBytes:       -1,
				DiskBudget:           budget,
				FreeDiskReserveBytes: -1,
			}
		}

		_, err := f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
			Name:        f.exportRes,
			Statement:   "SELECT g, repeat('x', 200) FROM generate_series(1, 200) g",
			Format:      v1pb.ExportFormat_CSV,
			Destination: v1pb.ExportDestination_SHAREPOINT,
		}))
		require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
		require.Zero(t, f.spClient.uploadCalls.Load())
		require.Zero(t, budget.Used(), "disk budget reservation must be released")
		requireNoOrphanSpoolFiles(t, f.dataDir)
	})

	t.Run("cumulative logical byte limit exceeded across multiple statements", func(t *testing.T) {
		t.Parallel()
		f := newPGExportFixture(t)
		memBudget := export.NewMemoryBudget(16 << 10)
		f.service.exportSpoolOptions = func(_ v1pb.ExportFormat, tempDir string, _ int64) export.SpoolOptions {
			return export.SpoolOptions{
				TempDir:              tempDir,
				DisableCompression:   true,
				FrameSize:            1024,
				MemoryBudget:         memBudget,
				MaxLogicalBytes:      3000,
				FreeDiskReserveBytes: -1,
			}
		}

		// Each statement produces ~2.1 KiB CSV (under 3000 B alone), exceeding 3000 B cumulatively on statement 2.
		stmt := "SELECT g, repeat('a', 100) FROM generate_series(1, 20) g; SELECT g, repeat('b', 100) FROM generate_series(1, 20) g"
		_, err := f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
			Name:        f.exportRes,
			Statement:   stmt,
			Format:      v1pb.ExportFormat_CSV,
			Destination: v1pb.ExportDestination_SHAREPOINT,
		}))
		require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
		require.Zero(t, f.spClient.uploadCalls.Load())
		require.Zero(t, memBudget.Used(), "memory budget reservation must be released")
		requireNoOrphanSpoolFiles(t, f.dataDir)
	})
}

func TestExportSharePointMultiStatementSharesMemoryBudget(t *testing.T) {
	t.Parallel()
	f := newPGExportFixture(t)

	const sharedMemLimit = 256 << 10
	memBudget := export.NewMemoryBudget(sharedMemLimit)
	diskBudget := export.NewDiskBudget(16 << 20)
	f.service.exportSpoolOptions = func(_ v1pb.ExportFormat, tempDir string, remainingLogicalBytes int64) export.SpoolOptions {
		return export.SpoolOptions{
			TempDir:              tempDir,
			DisableCompression:   true,
			FrameSize:            64 << 10,
			MemoryBudget:         memBudget,
			MaxLogicalBytes:      remainingLogicalBytes,
			DiskBudget:           diskBudget,
			FreeDiskReserveBytes: -1,
		}
	}

	// Four statements each produce ~150 KiB uncompressed CSV: each fits alone under the
	// 256 KiB shared budget, so statement 1 stays in RAM while statements 2-4 spill to disk.
	stmt := strings.Join([]string{
		"SELECT g, repeat('a', 145) AS payload FROM generate_series(1, 1000) g",
		"SELECT g, repeat('b', 145) AS payload FROM generate_series(1, 1000) g",
		"SELECT g, repeat('c', 145) AS payload FROM generate_series(1, 1000) g",
		"SELECT g, repeat('d', 145) AS payload FROM generate_series(1, 1000) g",
	}, "; ")

	wantTokens := []string{
		strings.Repeat("a", 145),
		strings.Repeat("b", 145),
		strings.Repeat("c", 145),
		strings.Repeat("d", 145),
	}

	var uploadedCount int
	f.spClient.uploadFn = func(_ context.Context, loc *sharepoint.Location, folderName string, files []sharepoint.File) (*sharepoint.Folder, error) {
		require.Len(t, files, 8)
		require.Greater(t, memBudget.Used(), int64(0))
		require.LessOrEqual(t, memBudget.Used(), int64(sharedMemLimit))
		require.Greater(t, diskBudget.Used(), int64(0))

		entries, err := os.ReadDir(filepath.Join(f.dataDir, "tmp"))
		require.NoError(t, err)
		spilledFiles := 0
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "export-") {
				spilledFiles++
			}
		}
		require.Equal(t, 3, spilledFiles, "statements 2-4 must spill to disk")

		for i := range 4 {
			sqlFile := files[i*2]
			resultFile := files[i*2+1]
			require.Equal(t, fmt.Sprintf("statement-%d.sql", i+1), sqlFile.Name)
			require.Equal(t, fmt.Sprintf("statement-%d.result.csv", i+1), resultFile.Name)

			spool, ok := resultFile.Source.(*export.FramedSpool)
			require.True(t, ok)
			if i == 0 {
				require.True(t, spool.InMemory(), "statement 1 must remain in RAM")
				require.Equal(t, spool.Size(), memBudget.Used())
			} else {
				require.False(t, spool.InMemory(), "statement %d must spill to disk", i+1)
			}

			csvData := readSharePointFile(t, resultFile)
			lines := strings.Split(strings.TrimSpace(string(csvData)), "\n")
			require.Len(t, lines, 1001, "header plus 1000 rows for statement %d", i+1)
			require.Equal(t, "g,payload", lines[0])
			require.Equal(t, fmt.Sprintf("1,%q", wantTokens[i]), lines[1])
			require.Equal(t, fmt.Sprintf("1000,%q", wantTokens[i]), lines[1000])
			uploadedCount++
		}
		return &sharepoint.Folder{Name: folderName, WebURL: loc.WebURL + "/" + folderName}, nil
	}

	resp, err := f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:        f.exportRes,
		Statement:   stmt,
		Format:      v1pb.ExportFormat_CSV,
		Destination: v1pb.ExportDestination_SHAREPOINT,
	}))
	require.NoError(t, err)
	require.NotEmpty(t, resp.Msg.Uri)
	require.Equal(t, 4, uploadedCount)
	require.Zero(t, memBudget.Used(), "memory budget must be released after export")
	require.Zero(t, diskBudget.Used(), "disk budget must be released after export")
	requireNoOrphanSpoolFiles(t, f.dataDir)
}

func TestAcquireExportSlotCancellationAndDeadline(t *testing.T) {
	t.Parallel()
	s := &SQLService{maxConcurrentExports: 1}
	release, err := s.acquireExportSlot(context.Background())
	require.NoError(t, err)
	defer release()

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = s.acquireExportSlot(canceledCtx)
	require.Equal(t, connect.CodeCanceled, connect.CodeOf(err))

	deadlineCtx, cancelDeadline := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelDeadline()
	_, err = s.acquireExportSlot(deadlineCtx)
	require.Equal(t, connect.CodeDeadlineExceeded, connect.CodeOf(err))
}

func TestExportConcurrencySemaphoreAndCancellation(t *testing.T) {
	t.Parallel()
	f := newPGExportFixture(t)
	f.service.maxConcurrentExports = 1

	inUpload := make(chan struct{})
	releaseUpload := make(chan struct{})
	secondResolved := make(chan struct{})
	var resolveCalls, uploadCalls atomic.Int32
	f.spClient.resolveFn = func(_ context.Context, _ string) (*sharepoint.Location, error) {
		if resolveCalls.Add(1) == 2 {
			close(secondResolved)
		}
		return f.spClient.location, nil
	}
	f.spClient.uploadFn = func(_ context.Context, loc *sharepoint.Location, folderName string, _ []sharepoint.File) (*sharepoint.Folder, error) {
		if uploadCalls.Add(1) == 1 {
			close(inUpload)
			<-releaseUpload
		}
		return &sharepoint.Folder{Name: folderName, WebURL: loc.WebURL + "/" + folderName}, nil
	}

	req := func() *connect.Request[v1pb.ExportRequest] {
		return connect.NewRequest(&v1pb.ExportRequest{
			Name:        f.exportRes,
			Statement:   "SELECT 1",
			Format:      v1pb.ExportFormat_CSV,
			Destination: v1pb.ExportDestination_SHAREPOINT,
		})
	}

	firstDone := make(chan error, 1)
	go func() {
		_, err := f.service.Export(f.ctx, req())
		firstDone <- err
	}()
	select {
	case <-inUpload:
	case err := <-firstDone:
		require.FailNowf(t, "first export finished before upload", "%v", err)
	}

	waitCtx, cancelWait := context.WithCancel(f.ctx)
	secondDone := make(chan error, 1)
	go func() {
		_, err := f.service.Export(waitCtx, req())
		secondDone <- err
	}()

	// Wait until the second Export finishes prepareExportDestination (the last step
	// before acquireExportSlot) so cancellation hits the semaphore deterministically.
	select {
	case <-secondResolved:
	case err := <-secondDone:
		require.FailNowf(t, "second export exited before reaching semaphore", "%v", err)
	}
	cancelWait()
	require.Equal(t, connect.CodeCanceled, connect.CodeOf(<-secondDone))
	require.Equal(t, int32(1), uploadCalls.Load(), "canceled waiter must not enter export")

	close(releaseUpload)
	require.NoError(t, <-firstDone)

	// After the first export releases its slot, another export succeeds.
	_, err := f.service.Export(f.ctx, req())
	require.NoError(t, err)
	require.Equal(t, int32(2), uploadCalls.Load())
}

func TestExportStreamTimeoutAndCancellationPG(t *testing.T) {
	t.Parallel()

	t.Run("query timeout returns timeout reached", func(t *testing.T) {
		t.Parallel()
		f := newPGExportFixture(t)
		_, err := f.stores.UpsertSetting(f.ctx, &store.SettingMessage{
			Name:      storepb.SettingName_WORKSPACE_PROFILE,
			Workspace: "default",
			Value: &storepb.WorkspaceProfileSetting{
				QueryTimeout: durationpb.New(time.Second),
			},
		})
		require.NoError(t, err)

		_, err = f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
			Name:        f.exportRes,
			Statement:   "SELECT pg_sleep(5)",
			Format:      v1pb.ExportFormat_CSV,
			Destination: v1pb.ExportDestination_SHAREPOINT,
		}))
		require.ErrorContains(t, err, "timeout reached: 1s")
		require.Zero(t, f.spClient.uploadCalls.Load())
	})

	t.Run("caller cancellation returns CodeCanceled", func(t *testing.T) {
		t.Parallel()
		f := newPGExportFixture(t)
		reqCtx, cancel := context.WithCancel(f.ctx)
		defer cancel()

		done := make(chan error, 1)
		go func() {
			_, err := f.service.Export(reqCtx, connect.NewRequest(&v1pb.ExportRequest{
				Name:        f.exportRes,
				Statement:   "SELECT pg_sleep(5)",
				Format:      v1pb.ExportFormat_CSV,
				Destination: v1pb.ExportDestination_SHAREPOINT,
			}))
			done <- err
		}()

		// Wait until PostgreSQL confirms pg_sleep is actively executing before
		// canceling reqCtx so pg/driver reports SQLSTATE 57014 via OnResultEnd.
		require.Eventually(t, func() bool {
			var running int
			err := f.targetDB.QueryRowContext(f.ctx,
				`SELECT count(*) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid() AND state = 'active' AND query LIKE '%pg_sleep%'`,
				f.dbName,
			).Scan(&running)
			return err == nil && running > 0
		}, 3*time.Second, 20*time.Millisecond)
		cancel()

		err := <-done
		require.Equal(t, connect.CodeCanceled, connect.CodeOf(err))
		require.Equal(t, "canceled: the request was canceled before the query finished", err.Error())
		require.Zero(t, f.spClient.uploadCalls.Load())
	})
}

func TestExportStreamMaskingLazySyncPredicateRefusalAndErrorRedaction(t *testing.T) {
	t.Parallel()
	f := newPGExportFixture(t)

	_, err := f.targetDB.ExecContext(f.ctx, `
		CREATE TABLE public.users (id int, ssn text, note text);
		INSERT INTO public.users VALUES (1, '111-11-1111', 'alpha'), (2, '222-22-2222', 'beta');
	`)
	require.NoError(t, err)
	require.NoError(t, f.syncer.SyncDatabaseSchema(f.ctx, f.database))

	maskingPolicy, err := protojson.Marshal(&storepb.MaskingRulePolicy{
		Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
			Id:        "mask-ssn",
			Condition: &expr.Expr{Expression: `resource.column_name == "ssn"`},
			Algorithm: &storepb.Algorithm{
				Mask: &storepb.Algorithm_FullMask_{
					FullMask: &storepb.Algorithm_FullMask{Substitution: "***MASKED***"},
				},
			},
		}},
	})
	require.NoError(t, err)
	_, err = f.stores.CreatePolicy(f.ctx, &store.PolicyMessage{
		Workspace:    "default",
		ResourceType: storepb.Policy_WORKSPACE,
		Resource:     common.FormatWorkspace("default"),
		Type:         storepb.Policy_MASKING_RULE,
		Payload:      string(maskingPolicy),
		Enforce:      true,
	})
	require.NoError(t, err)

	var uploaded map[string][]byte
	f.spClient.uploadFn = func(_ context.Context, loc *sharepoint.Location, folderName string, files []sharepoint.File) (*sharepoint.Folder, error) {
		uploaded = make(map[string][]byte, len(files))
		for _, file := range files {
			uploaded[file.Name] = readSharePointFile(t, file)
		}
		return &sharepoint.Folder{Name: folderName, WebURL: loc.WebURL + "/" + folderName}, nil
	}

	// 1. Streamed SharePoint CSV export masks ssn.
	_, err = f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:        f.exportRes,
		Statement:   "SELECT id, ssn, note FROM public.users ORDER BY id",
		Format:      v1pb.ExportFormat_CSV,
		Destination: v1pb.ExportDestination_SHAREPOINT,
	}))
	require.NoError(t, err)
	csvText := string(uploaded["statement-1.result.csv"])
	require.Contains(t, csvText, "***MASKED***")
	require.Contains(t, csvText, "alpha")
	require.NotContains(t, csvText, "111-11-1111")
	require.NotContains(t, csvText, "222-22-2222")

	// 2. Streamed Download ZIP export masks ssn (and SQL format resolves table once).
	dlResp, err := f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:        f.exportRes,
		Statement:   "SELECT id, ssn, note FROM public.users ORDER BY id",
		Format:      v1pb.ExportFormat_SQL,
		Destination: v1pb.ExportDestination_DOWNLOAD,
	}))
	require.NoError(t, err)
	entries := readZip(t, dlResp.Msg.Content, "")
	require.Len(t, entries, 2)
	sqlText := string(entries[1].content)
	require.Contains(t, sqlText, `INSERT INTO "public"."users" ("id","ssn","note") VALUES (1,'***MASKED***','alpha');`)
	require.NotContains(t, sqlText, "111-11-1111")

	// 3. Sensitive WHERE predicate is refused before touching SharePoint.
	uploadsBefore := f.spClient.uploadCalls.Load()
	_, err = f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:        f.exportRes,
		Statement:   "SELECT id FROM public.users WHERE ssn = '111-11-1111'",
		Format:      v1pb.ExportFormat_CSV,
		Destination: v1pb.ExportDestination_SHAREPOINT,
	}))
	require.ErrorContains(t, err, "Using sensitive columns in query conditions is not allowed")
	require.Equal(t, uploadsBefore, f.spClient.uploadCalls.Load())

	// 4. Execution error touching a masked column is redacted before touching SharePoint.
	_, err = f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:        f.exportRes,
		Statement:   "SELECT ssn::int FROM public.users",
		Format:      v1pb.ExportFormat_CSV,
		Destination: v1pb.ExportDestination_SHAREPOINT,
	}))
	require.ErrorContains(t, err, "Error details are hidden because the query references columns with data masking policies")
	require.NotContains(t, err.Error(), "111-11-1111")
	require.Equal(t, uploadsBefore, f.spClient.uploadCalls.Load())

	// 5. Synced view resolves column lineage through the view and masks ssn, and
	// a sensitive WHERE predicate on the view column is refused without touching SharePoint.
	_, err = f.targetDB.ExecContext(f.ctx, `CREATE VIEW public.v_users AS SELECT id, ssn FROM public.users`)
	require.NoError(t, err)
	require.NoError(t, f.syncer.SyncDatabaseSchema(f.ctx, f.database))

	_, err = f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:        f.exportRes,
		Statement:   "SELECT id, ssn FROM public.v_users ORDER BY id",
		Format:      v1pb.ExportFormat_CSV,
		Destination: v1pb.ExportDestination_SHAREPOINT,
	}))
	require.NoError(t, err)
	viewCSV := string(uploaded["statement-1.result.csv"])
	require.Contains(t, viewCSV, "***MASKED***")
	require.NotContains(t, viewCSV, "111-11-1111")

	uploadsBefore = f.spClient.uploadCalls.Load()
	_, err = f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:        f.exportRes,
		Statement:   "SELECT id FROM public.v_users WHERE ssn = '111-11-1111'",
		Format:      v1pb.ExportFormat_CSV,
		Destination: v1pb.ExportDestination_SHAREPOINT,
	}))
	require.ErrorContains(t, err, "Using sensitive columns in query conditions is not allowed")
	require.Equal(t, uploadsBefore, f.spClient.uploadCalls.Load())

	// 6. Stale metadata with unresolved columns triggers automatic metadata sync
	// inside StreamExport and masks ssn from the freshly synced schema.
	stored, err := f.stores.UpsertDBSchema(f.ctx, f.instance.ResourceID, f.dbName, &metadatapb.DatabaseSchemaMetadata{
		Name: f.dbName,
		Schemas: []*metadatapb.SchemaMetadata{{
			Name:   "public",
			Tables: []*metadatapb.TableMetadata{{Name: "users"}},
		}},
	}, nil, time.Now())
	require.NoError(t, err)
	require.True(t, stored)

	_, err = f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:        f.exportRes,
		Statement:   "SELECT id, ssn FROM public.users ORDER BY id",
		Format:      v1pb.ExportFormat_CSV,
		Destination: v1pb.ExportDestination_SHAREPOINT,
	}))
	require.NoError(t, err)
	resyncedCSV := string(uploaded["statement-1.result.csv"])
	require.Contains(t, resyncedCSV, "***MASKED***")
	require.NotContains(t, resyncedCSV, "111-11-1111")
}

func TestExportSharePointLarge200kRowsFlatHeap(t *testing.T) {
	f := newPGExportFixture(t)

	// Force disk spill into <DataDir>/tmp with a 2 MiB RAM ceiling while keeping
	// the default 20 MiB zstd frame size so the full streaming + spill + ReadAt
	// upload path is exercised.
	f.service.exportSpoolOptions = func(format v1pb.ExportFormat, tempDir string, maxLogicalBytes int64) export.SpoolOptions {
		return export.SpoolOptions{
			TempDir:              tempDir,
			DisableCompression:   format == v1pb.ExportFormat_XLSX,
			FrameSize:            export.DefaultSpoolFrameSize,
			MaxMemoryBytes:       2 << 20,
			MaxLogicalBytes:      maxLogicalBytes,
			FreeDiskReserveBytes: -1,
		}
	}

	const wantRows = 200_000
	stmt := fmt.Sprintf("SELECT g, md5(g::text) AS h, repeat('x', 200) AS pad FROM generate_series(1, %d) g", wantRows)

	runtime.GC() //nolint:revive // settle live heap before measuring export delta
	var beforeStats runtime.MemStats
	runtime.ReadMemStats(&beforeStats)

	var (
		totalUploadedBytes int64
		newlineCount       int64
		duringHeapInuse    uint64
		spilledFileSeen    bool
	)
	f.spClient.uploadFn = func(_ context.Context, loc *sharepoint.Location, folderName string, files []sharepoint.File) (*sharepoint.Folder, error) {
		require.Len(t, files, 2)
		resultFile := files[1]
		require.NotNil(t, resultFile.Source)

		if entries, err := os.ReadDir(filepath.Join(f.dataDir, "tmp")); err == nil {
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), "export-") {
					spilledFileSeen = true
				}
			}
		}

		// Stream chunks through a single reusable buffer, discarding bytes after counting.
		chunkBuf := make([]byte, sharepoint.UploadChunkSize)
		total := resultFile.Source.Size()
		var off int64
		for off < total {
			n := int(min(int64(len(chunkBuf)), total-off))
			readN, err := resultFile.Source.ReadAt(chunkBuf[:n], off)
			if err != nil && !errors.Is(err, io.EOF) {
				return nil, err
			}
			require.Equal(t, n, readN)
			totalUploadedBytes += int64(readN)
			newlineCount += int64(bytes.Count(chunkBuf[:readN], []byte{'\n'}))
			off += int64(readN)
		}

		runtime.GC() //nolint:revive // settle live heap before measuring export delta
		var duringStats runtime.MemStats
		runtime.ReadMemStats(&duringStats)
		duringHeapInuse = duringStats.HeapInuse

		return &sharepoint.Folder{Name: folderName, WebURL: loc.WebURL + "/" + folderName}, nil
	}

	resp, err := f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:        f.exportRes,
		Statement:   stmt,
		Format:      v1pb.ExportFormat_CSV,
		Destination: v1pb.ExportDestination_SHAREPOINT,
	}))
	require.NoError(t, err)
	require.NotEmpty(t, resp.Msg.Uri)

	runtime.GC() //nolint:revive // settle live heap before measuring export delta
	var afterStats runtime.MemStats
	runtime.ReadMemStats(&afterStats)

	var duringDelta int64
	if duringHeapInuse > beforeStats.HeapInuse {
		duringDelta = int64(duringHeapInuse - beforeStats.HeapInuse)
	}
	var afterDelta int64
	if afterStats.HeapInuse > beforeStats.HeapInuse {
		afterDelta = int64(afterStats.HeapInuse - beforeStats.HeapInuse)
	}
	t.Logf("200k-row CSV SharePoint export: uploaded=%.2f MiB, rows=%d, spilled=%v, heapInuse before=%.2f MiB during=%.2f MiB (delta=%.2f MiB) after=%.2f MiB (delta=%.2f MiB)",
		float64(totalUploadedBytes)/(1<<20),
		newlineCount,
		spilledFileSeen,
		float64(beforeStats.HeapInuse)/(1<<20),
		float64(duringHeapInuse)/(1<<20),
		float64(duringDelta)/(1<<20),
		float64(afterStats.HeapInuse)/(1<<20),
		float64(afterDelta)/(1<<20),
	)

	require.Greater(t, totalUploadedBytes, int64(45<<20), "200k rows of >230 bytes should exceed 45 MiB raw CSV")
	// CSV encoder writes header + "\n" + row1 + "\n" + ... + rowN (no trailing newline), so newlineCount == wantRows.
	require.Equal(t, int64(wantRows), newlineCount)
	require.Less(t, duringDelta, int64(120<<20), "streaming export heap delta during upload must stay bounded")
	require.Less(t, afterDelta, int64(120<<20), "streaming export heap delta after upload must stay bounded")
	requireNoOrphanSpoolFiles(t, f.dataDir)

	// Verify XLSX streaming end-to-end through FramedSpool (DisableCompression: true) round-trips cleanly.
	var xlsxBytes []byte
	f.spClient.uploadFn = func(_ context.Context, loc *sharepoint.Location, folderName string, files []sharepoint.File) (*sharepoint.Folder, error) {
		require.Len(t, files, 2)
		require.Equal(t, "statement-1.result.xlsx", files[1].Name)
		xlsxBytes = readSharePointFile(t, files[1])
		return &sharepoint.Folder{Name: folderName, WebURL: loc.WebURL + "/" + folderName}, nil
	}
	_, err = f.service.Export(f.ctx, connect.NewRequest(&v1pb.ExportRequest{
		Name:        f.exportRes,
		Statement:   "SELECT g, md5(g::text) AS h FROM generate_series(1, 1000) g",
		Format:      v1pb.ExportFormat_XLSX,
		Destination: v1pb.ExportDestination_SHAREPOINT,
	}))
	require.NoError(t, err)
	wb, err := excelize.OpenReader(bytes.NewReader(xlsxBytes))
	require.NoError(t, err)
	defer func() { _ = wb.Close() }()
	rows, err := wb.GetRows("Sheet1")
	require.NoError(t, err)
	require.Len(t, rows, 1001)
	require.Equal(t, []string{"g", "h"}, rows[0])
	require.Equal(t, "1000", rows[1000][0])
	requireNoOrphanSpoolFiles(t, f.dataDir)
}
