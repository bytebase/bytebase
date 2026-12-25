package v1

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	celast "github.com/google/cel-go/common/ast"
	celoperators "github.com/google/cel-go/common/operators"
	"github.com/pkg/errors"
	"github.com/sourcegraph/conc/pool"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	omnidriver "github.com/bytebase/omni/driver"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/component/sample"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/drivers"
	"github.com/bytebase/bytebase/backend/runner/schemasync"
	"github.com/bytebase/bytebase/backend/store"
)

// InstanceService implements the instance service.
type InstanceService struct {
	v1connect.UnimplementedInstanceServiceHandler
	store          *store.Store
	secret         string
	profile        *config.Profile
	licenseService *enterprise.LicenseService
	dbFactory      *dbfactory.DBFactory
	schemaSyncer   *schemasync.Syncer
	sampleManager  sample.Manager
}

// batchSyncInstancesConcurrency lets a batch get past several unresponsive hosts
// while using well under the metadata database pool, which holds at most 50.
const batchSyncInstancesConcurrency = 20

const (
	connectionCategoryHeader             = "bytebase-connection-failure-category"
	connectionCategoryNetworkUnreachable = "network_unreachable"
	connectionCategoryAuthFailed         = "auth_failed"
	connectionCategoryPermissionDenied   = "permission_denied"
	connectionCategorySSLTLSFailed       = "ssl_tls_failed"
	connectionCategoryTimeout            = "timeout"
	connectionCategoryUnsupportedEngine  = "unsupported_engine"
	connectionCategoryUnknown            = "unknown"
	connectionCategorySuccess            = "success"
)

func classifyConnectionFailure(err error) string {
	if err == nil {
		return connectionCategorySuccess
	}
	var connectErr *connect.Error
	if errors.As(err, &connectErr) && connectErr == nil {
		return connectionCategorySuccess
	}
	var failure *connectionFailure
	if errors.As(err, &failure) {
		return failure.category
	}
	text := strings.ToLower(err.Error())
	switch {
	case strings.Contains(text, "timeout"),
		strings.Contains(text, "timed out"),
		strings.Contains(text, "deadline exceeded"):
		return connectionCategoryTimeout
	case strings.Contains(text, "ssl"),
		strings.Contains(text, "tls"),
		strings.Contains(text, "certificate"),
		strings.Contains(text, "x509"):
		return connectionCategorySSLTLSFailed
	case strings.Contains(text, "permission denied"),
		strings.Contains(text, "insufficient permission"),
		strings.Contains(text, "insufficient privilege"),
		strings.Contains(text, "not authorized"):
		return connectionCategoryPermissionDenied
	case strings.Contains(text, "password"),
		strings.Contains(text, "authentication"),
		strings.Contains(text, "auth failed"),
		strings.Contains(text, "login failed"),
		strings.Contains(text, "invalid credential"),
		strings.Contains(text, "invalid password"),
		strings.Contains(text, "access denied"):
		return connectionCategoryAuthFailed
	case strings.Contains(text, "unsupported"):
		return connectionCategoryUnsupportedEngine
	case strings.Contains(text, "network"),
		strings.Contains(text, "unreachable"),
		strings.Contains(text, "no route"),
		strings.Contains(text, "no such host"),
		strings.Contains(text, "unknown host"),
		strings.Contains(text, "enotfound"),
		strings.Contains(text, "econnrefused"),
		strings.Contains(text, "connection refused"),
		strings.Contains(text, "connection reset"),
		strings.Contains(text, "could not translate host"):
		return connectionCategoryNetworkUnreachable
	default:
		return connectionCategoryUnknown
	}
}

// connectionFailure is the cause of a failed connection test. ErrorInterceptor
// sends its category to the client in connectionCategoryHeader.
type connectionFailure struct {
	category string
	err      error
}

func (e *connectionFailure) Error() string { return e.err.Error() }

func (e *connectionFailure) Unwrap() error { return e.err }

func newConnectionTestError(code connect.Code, err error, message string) *connect.Error {
	return connect.Errorf(code, "%s: %v", message, err).
		WithCause(&connectionFailure{category: classifyConnectionFailure(err), err: err})
}

func buildInstanceConnectionLogAttrs(method string, category string, instance *store.InstanceMessage, dataSource *storepb.DataSource, elapsed time.Duration) []any {
	attrs := []any{
		slog.String("method", method),
		slog.String("category", category),
		slog.Int64("elapsed_ms", elapsed.Milliseconds()),
		slog.Bool("has_ssl", hasDataSourceSSL(dataSource)),
		slog.Bool("has_ssh", hasDataSourceSSH(dataSource)),
		slog.Bool("has_external_secret", dataSource.GetExternalSecret() != nil),
	}
	if instance != nil {
		attrs = append(attrs, slog.String("engine", instance.Metadata.GetEngine().String()))
	}
	if dataSource != nil {
		attrs = append(attrs, slog.String("data_source_type", dataSource.GetType().String()))
	}
	return attrs
}

func hasDataSourceSSL(dataSource *storepb.DataSource) bool {
	return dataSource.GetUseSsl() ||
		dataSource.GetSslCa() != "" ||
		dataSource.GetObfuscatedSslCa() != "" ||
		dataSource.GetSslCert() != "" ||
		dataSource.GetObfuscatedSslCert() != "" ||
		dataSource.GetSslKey() != "" ||
		dataSource.GetObfuscatedSslKey() != "" ||
		dataSource.GetSslCaPath() != "" ||
		dataSource.GetObfuscatedSslCaPath() != "" ||
		dataSource.GetSslCertPath() != "" ||
		dataSource.GetObfuscatedSslCertPath() != "" ||
		dataSource.GetSslKeyPath() != "" ||
		dataSource.GetObfuscatedSslKeyPath() != ""
}

func hasDataSourceSSH(dataSource *storepb.DataSource) bool {
	return dataSource.GetSshHost() != "" ||
		dataSource.GetSshPort() != "" ||
		dataSource.GetSshUser() != "" ||
		dataSource.GetSshPassword() != "" ||
		dataSource.GetObfuscatedSshPassword() != "" ||
		dataSource.GetSshPrivateKey() != "" ||
		dataSource.GetObfuscatedSshPrivateKey() != ""
}

func (s *InstanceService) checkAndLogInstanceConnection(ctx context.Context, method string, instance *store.InstanceMessage, dataSource *storepb.DataSource) *connect.Error {
	start := time.Now()

	err := func() *connect.Error {
		driver, err := s.dbFactory.GetDataSourceDriver(
			ctx, instance, dataSource,
			db.ConnectionContext{
				ReadOnly: dataSource.GetType() == storepb.DataSourceType_READ_ONLY,
			},
		)
		if err != nil {
			return newConnectionTestError(connect.CodeInternal, err, "failed to get database driver")
		}
		defer driver.Close(ctx)
		if err := driver.Ping(ctx); err != nil {
			return newConnectionTestError(connect.CodeInvalidArgument, err, "failed to connect to database")
		}
		return nil
	}()
	category := classifyConnectionFailure(err)
	slog.Info("instance connection check completed", buildInstanceConnectionLogAttrs(method, category, instance, dataSource, time.Since(start))...)
	return err
}

// NewInstanceService creates a new InstanceService.
func NewInstanceService(store *store.Store, secret string, profile *config.Profile, licenseService *enterprise.LicenseService, dbFactory *dbfactory.DBFactory, schemaSyncer *schemasync.Syncer, sampleManager sample.Manager) *InstanceService {
	return &InstanceService{
		store:          store,
		secret:         secret,
		profile:        profile,
		licenseService: licenseService,
		dbFactory:      dbFactory,
		schemaSyncer:   schemaSyncer,
		sampleManager:  sampleManager,
	}
}

// GetInstance gets an instance.
func (s *InstanceService) GetInstance(ctx context.Context, req *v1pb.GetInstanceRequest) (*v1pb.Instance, error) {
	instance, err := getInstanceMessage(ctx, s.store, req.Name)
	if err != nil {
		return nil, err
	}
	result := s.convertToV1Instance(ctx, instance)
	return result, nil
}

// ListInstances lists all instances.
func (s *InstanceService) ListInstances(ctx context.Context, req *v1pb.ListInstancesRequest) (*v1pb.ListInstancesResponse, error) {
	offset, err := parseLimitAndOffset(&pageSize{
		token:   req.PageToken,
		limit:   int(req.PageSize),
		maximum: 1000,
	})
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	parentProjectID, err := s.getProjectInstanceParent(ctx, req.Parent)
	if err != nil {
		return nil, err
	}

	find := &store.FindInstanceMessage{
		Workspace:     common.GetWorkspaceIDFromContext(ctx),
		ProjectID:     parentProjectID,
		WorkspaceOnly: parentProjectID == nil,
		ShowDeleted:   req.ShowDeleted,
		Limit:         &limitPlusOne,
		Offset:        &offset.offset,
	}
	filterQ, err := store.GetListInstanceFilter(req.Filter)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if err := validateProjectInstanceListFilter(parentProjectID, req.Filter); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	find.FilterQ = filterQ

	orderByKeys, err := store.GetInstanceOrders(req.OrderBy)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	find.OrderByKeys = orderByKeys

	instances, err := s.store.ListInstances(ctx, find)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}

	nextPageToken := ""
	if len(instances) == limitPlusOne {
		instances = instances[:offset.limit]
		if nextPageToken, err = offset.getNextPageToken(); err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to marshal next page token: %v", err).WithCause(err)
		}
	}

	response := &v1pb.ListInstancesResponse{
		NextPageToken: nextPageToken,
	}
	activated := s.licenseService.InstanceActivation(ctx, common.GetWorkspaceIDFromContext(ctx))
	for _, instance := range instances {
		ins := convertToV1Instance(instance, activated(instance))
		response.Instances = append(response.Instances, ins)
	}
	return response, nil
}

func validateProjectInstanceListFilter(parentProjectID *string, filter string) error {
	if parentProjectID == nil || filter == "" {
		return nil
	}
	ast, err := common.ParseCELFilter(filter)
	if err != nil {
		return err
	}

	var validate func(celast.Expr) error
	validate = func(expr celast.Expr) error {
		if expr.Kind() != celast.CallKind {
			return nil
		}
		call := expr.AsCall()
		switch call.FunctionName() {
		case celoperators.LogicalAnd, celoperators.LogicalOr:
			for _, arg := range call.Args() {
				if err := validate(arg); err != nil {
					return err
				}
			}
		case celoperators.Equals:
			variable, value := getVariableAndValueFromExpr(expr)
			if variable != "project" {
				break
			}
			projectName, ok := value.(string)
			if !ok {
				return nil
			}
			projectID, err := common.GetProjectID(projectName)
			if err != nil {
				return errors.Errorf("invalid project filter %q", projectName)
			}
			if projectID != *parentProjectID {
				return errors.Errorf("project filter %q does not match parent %q", projectName, common.FormatProject(*parentProjectID))
			}
		default:
			for _, arg := range call.Args() {
				if err := validate(arg); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return validate(ast.NativeRep().Expr())
}

// ListInstanceDatabase list all databases in the instance.
func (s *InstanceService) ListInstanceDatabase(ctx context.Context, req *v1pb.ListInstanceDatabaseRequest) (*v1pb.ListInstanceDatabaseResponse, error) {
	var instanceMessage *store.InstanceMessage

	if req.Instance != nil {
		projectID, instanceID, err := common.GetInstanceResourceName(req.Name)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		if projectID != nil {
			parent := common.FormatProject(*projectID)
			projectID, err = s.getProjectInstanceParent(ctx, &parent)
			if err != nil {
				return nil, err
			}
		}

		if instanceMessage, err = convertToStoreInstance(instanceID, req.Instance); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		instanceMessage.Workspace = common.GetWorkspaceIDFromContext(ctx)
		instanceMessage.ProjectID = projectID
		for _, ds := range instanceMessage.Metadata.GetDataSources() {
			if err := validateAndSanitizeDataSourceTLS(ds); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
			}
		}
		if err := s.checkInstanceDataSources(ctx, instanceMessage, instanceMessage.Metadata.GetDataSources()); err != nil {
			return nil, err
		}
	} else {
		instance, err := getInstanceMessage(ctx, s.store, req.Name)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		instanceMessage = instance
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	instanceMeta, err := s.schemaSyncer.GetInstanceMeta(ctx, instanceMessage)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}

	response := &v1pb.ListInstanceDatabaseResponse{}
	for _, database := range instanceMeta.Databases {
		response.Databases = append(response.Databases, database.Name)
	}
	return response, nil
}

// CreateInstance creates an instance.
func (s *InstanceService) CreateInstance(ctx context.Context, req *v1pb.CreateInstanceRequest) (*v1pb.Instance, error) {
	return s.createInstanceWithSync(ctx, req, true)
}

func (s *InstanceService) createInstanceWithSync(ctx context.Context, req *v1pb.CreateInstanceRequest, sync bool) (*v1pb.Instance, error) {
	if req.Instance == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "instance must be set")
	}
	if !common.IsValidResourceID(req.InstanceId) {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid instance ID %v", req.InstanceId)
	}

	projectID, err := s.getProjectInstanceParent(ctx, req.Parent)
	if err != nil {
		return nil, err
	}

	if err := validateLabels(req.Instance.Labels); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	instanceMessage, err := convertToStoreInstance(req.InstanceId, req.Instance)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	// Set the workspace ID early so that workspace-scoped license checks
	// (e.g. EXTERNAL_SECRET_MANAGER) work during the ValidateOnly test
	// connection below, before the instance is persisted.
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	instanceMessage.Workspace = workspaceID
	instanceMessage.ProjectID = projectID
	if instanceMessage.EnvironmentID != nil {
		if err := s.checkEnvironmentExists(ctx, workspaceID, *instanceMessage.EnvironmentID); err != nil {
			return nil, err
		}
	}
	for _, ds := range instanceMessage.Metadata.GetDataSources() {
		if err := validateAndSanitizeDataSourceTLS(ds); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
	}
	if err := s.checkInstanceDataSources(ctx, instanceMessage, instanceMessage.Metadata.GetDataSources()); err != nil {
		return nil, err
	}

	// Test connection.
	if req.ValidateOnly {
		for _, ds := range instanceMessage.Metadata.GetDataSources() {
			if err := s.checkAndLogInstanceConnection(ctx, v1connect.InstanceServiceCreateInstanceProcedure, instanceMessage, ds); err != nil {
				return nil, err
			}
		}

		result := s.convertToV1Instance(ctx, instanceMessage)
		return result, nil
	}

	instance, err := s.store.CreateInstance(ctx, instanceMessage)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, connect.Errorf(connect.CodeAlreadyExists, "instance ID %q already exists", req.InstanceId)
		}
		return nil, instanceWriteError(err)
	}

	if !sync {
		return s.convertToV1Instance(ctx, instance), nil
	}

	driver, err := s.dbFactory.GetAdminDatabaseDriver(ctx, instance, nil /* database */, db.ConnectionContext{})
	if err == nil {
		defer driver.Close(ctx)
		updatedInstance, _, newDatabases, err := s.schemaSyncer.SyncInstance(ctx, instance)
		if err != nil {
			slog.Warn("Failed to sync instance",
				slog.String("instance", instance.ResourceID),
				log.BBError(err))
		} else {
			instance = updatedInstance
		}
		if instance.Metadata.SyncDatabases == nil {
			// Sync all databases in the instance asynchronously.
			s.schemaSyncer.SyncAllDatabases(ctx, instance)
		} else {
			s.schemaSyncer.SyncDatabasesAsync(newDatabases)
		}
	}

	result := s.convertToV1Instance(ctx, instance)
	return result, nil
}

// PrepareSampleProjectInstance provisions a Sample Project Instance for the
// requested project. The lifetime entitlement itself is enforced by the
// lifecycle manager under a workspace row lock.
func (s *InstanceService) PrepareSampleProjectInstance(ctx context.Context, req *v1pb.PrepareSampleProjectInstanceRequest) (*v1pb.Instance, error) {
	projectID, err := s.getSampleProjectInstanceParent(ctx, &req.Parent)
	if err != nil {
		return nil, err
	}
	if projectID == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "Sample Project Instance parent is required")
	}
	if s.sampleManager == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "Sample Project Instance is not configured")
	}
	if err := s.sampleManager.CheckAvailable(ctx); err != nil {
		return nil, sampleProjectInstanceConnectError(err)
	}
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	if err := s.store.CheckInstanceCapacity(ctx, workspaceID); err != nil {
		return nil, instanceWriteError(err)
	}
	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	instance, err := s.sampleManager.PrepareSampleProjectInstance(ctx, sample.PrepareRequest{
		WorkspaceID: workspaceID,
		ProjectID:   *projectID,
	})
	if err != nil {
		return nil, sampleProjectInstanceConnectError(err)
	}
	return s.convertToV1Instance(ctx, instance), nil
}

func sampleProjectInstanceConnectError(err error) error {
	if mapped := capacityError(err); mapped != nil {
		return mapped
	}
	switch sample.FailureKindOf(err) {
	case sample.FailureFailedPrecondition:
		return connect.NewError(connect.CodeFailedPrecondition, err.Error()).WithCause(err)
	case sample.FailureUnavailable:
		return connect.NewError(connect.CodeUnavailable, err.Error()).WithCause(err)
	case sample.FailureDeadlineExceeded:
		return connect.NewError(connect.CodeDeadlineExceeded, err.Error()).WithCause(err)
	default:
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
}

func (s *InstanceService) getSampleProjectInstanceParent(ctx context.Context, parent *string) (*string, error) {
	projectID, err := s.getProjectInstanceParent(ctx, parent)
	if err == nil || connect.CodeOf(err) != connect.CodeNotFound || parent == nil {
		return projectID, err
	}
	_, parseErr := common.GetProjectID(*parent)
	if parseErr != nil {
		return nil, err
	}
	reservation, storeErr := s.store.GetSampleInstanceSetup(ctx, common.GetWorkspaceIDFromContext(ctx))
	if storeErr != nil {
		return nil, connect.NewError(connect.CodeInternal, storeErr.Error()).WithCause(storeErr)
	}
	if reservation != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "Sample Project Instance entitlement is already consumed")
	}
	return nil, err
}

func (s *InstanceService) getProjectInstanceParent(ctx context.Context, parent *string) (*string, error) {
	if parent == nil {
		return nil, nil
	}
	projectID, err := common.GetProjectID(*parent)
	if err != nil || projectID == "-" {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid instance parent %q", *parent)
	}
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	if common.IsDefaultProject(workspaceID, projectID) {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "default project %q cannot own instances", *parent)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		ResourceID: &projectID,
		Workspace:  workspaceID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if project == nil || project.Deleted {
		return nil, connect.Errorf(connect.CodeNotFound, "project %q not found", *parent)
	}
	return &projectID, nil
}

type environmentNotFoundError struct {
	id string
}

func (e *environmentNotFoundError) Error() string {
	return fmt.Sprintf("environment %q not found", e.id)
}

func (s *InstanceService) checkEnvironmentExists(ctx context.Context, workspaceID, environmentID string) error {
	environment, err := s.store.GetEnvironmentByID(ctx, workspaceID, environmentID)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if environment == nil {
		missing := &environmentNotFoundError{id: environmentID}
		return connect.NewError(connect.CodeNotFound, missing.Error()).WithCause(missing)
	}
	return nil
}

func instanceWithMetadata(instance *store.InstanceMessage, metadata *storepb.Instance) *store.InstanceMessage {
	candidate := *instance
	candidate.Metadata = metadata
	return &candidate
}

func (s *InstanceService) convertToV1Instance(ctx context.Context, instance *store.InstanceMessage) *v1pb.Instance {
	return convertToV1Instance(instance, s.licenseService.IsInstanceEffectivelyActivated(ctx, common.GetWorkspaceIDFromContext(ctx), instance))
}

func (s *InstanceService) checkInstanceDataSources(ctx context.Context, instance *store.InstanceMessage, dataSources []*storepb.DataSource) error {
	for _, ds := range dataSources {
		if err := s.checkDataSource(ctx, instance, ds); err != nil {
			return err
		}
	}
	if err := store.ValidateDataSources(dataSources); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	return nil
}

func validateAndSanitizeDataSourceTLS(ds *storepb.DataSource) error {
	if !ds.GetUseSsl() {
		ds.SslCa = ""
		ds.SslCert = ""
		ds.SslKey = ""
		ds.SslCaPath = ""
		ds.SslCertPath = ""
		ds.SslKeyPath = ""
		return nil
	}
	for _, conflict := range []struct {
		inlineField string
		pathField   string
		inlineValue string
		pathValue   string
	}{
		{"ssl_ca", "ssl_ca_path", ds.GetSslCa(), ds.GetSslCaPath()},
		{"ssl_cert", "ssl_cert_path", ds.GetSslCert(), ds.GetSslCertPath()},
		{"ssl_key", "ssl_key_path", ds.GetSslKey(), ds.GetSslKeyPath()},
	} {
		if conflict.inlineValue != "" && conflict.pathValue != "" {
			return errors.Errorf("cannot set both %s and %s; clear one of them by including the field in the update_mask with an empty value when switching TLS material source", conflict.inlineField, conflict.pathField)
		}
	}
	for _, pathField := range []struct {
		field string
		path  string
	}{
		{"ssl_ca_path", ds.GetSslCaPath()},
		{"ssl_cert_path", ds.GetSslCertPath()},
		{"ssl_key_path", ds.GetSslKeyPath()},
	} {
		if pathField.path != "" && !filepath.IsAbs(pathField.path) {
			return errors.Errorf("%s must be an absolute path", pathField.field)
		}
	}
	if ds.GetSslCa() != "" {
		if err := validateInlineCAPEM([]byte(ds.GetSslCa())); err != nil {
			return errors.Wrap(err, "invalid ssl_ca PEM")
		}
	}
	certSet := ds.GetSslCert() != "" || ds.GetSslCertPath() != ""
	keySet := ds.GetSslKey() != "" || ds.GetSslKeyPath() != ""
	if certSet != keySet {
		return errors.New("ssl_cert and ssl_key must be both set or unset")
	}
	if ds.GetSslCert() != "" && ds.GetSslKey() != "" {
		if _, err := tls.X509KeyPair([]byte(ds.GetSslCert()), []byte(ds.GetSslKey())); err != nil {
			return errors.Wrap(err, "invalid ssl_cert or ssl_key PEM")
		}
	}
	if ds.GetSslCert() != "" && ds.GetSslKey() == "" {
		if err := validateInlineCertPEM([]byte(ds.GetSslCert())); err != nil {
			return errors.Wrap(err, "invalid ssl_cert PEM")
		}
	}
	if ds.GetSslKey() != "" && ds.GetSslCert() == "" {
		if err := validateInlineKeyPEM([]byte(ds.GetSslKey())); err != nil {
			return errors.Wrap(err, "invalid ssl_key PEM")
		}
	}
	return nil
}

func validateInlineCAPEM(data []byte) error {
	pool := x509.NewCertPool()
	if ok := pool.AppendCertsFromPEM(data); !ok {
		return errors.New("no valid CERTIFICATE PEM block found")
	}
	return nil
}

func validateInlineCertPEM(data []byte) error {
	var certs [][]byte
	for {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			break
		}
		if block.Type == "CERTIFICATE" {
			certs = append(certs, block.Bytes)
		}
	}
	if len(certs) == 0 {
		return errors.New("no CERTIFICATE PEM block found")
	}
	if _, err := x509.ParseCertificate(certs[0]); err != nil {
		return err
	}
	return nil
}

func validateInlineKeyPEM(data []byte) error {
	var block *pem.Block
	for {
		block, data = pem.Decode(data)
		if block == nil {
			return errors.New("no PRIVATE KEY PEM block found")
		}
		if block.Type == "PRIVATE KEY" || strings.HasSuffix(block.Type, " PRIVATE KEY") {
			break
		}
	}
	_, err := parseInlinePrivateKey(block.Bytes)
	return err
}

func parseInlinePrivateKey(der []byte) (any, error) {
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, nil
	}
	if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		switch key := key.(type) {
		case *rsa.PrivateKey, *ecdsa.PrivateKey, ed25519.PrivateKey:
			return key, nil
		default:
			return nil, errors.Errorf("unsupported private key type %T", key)
		}
	}
	if key, err := x509.ParseECPrivateKey(der); err == nil {
		return key, nil
	}
	return nil, errors.New("failed to parse private key")
}

func (s *InstanceService) checkDataSource(ctx context.Context, instance *store.InstanceMessage, dataSource *storepb.DataSource) error {
	if dataSource.GetId() == "" {
		return connect.NewError(connect.CodeInvalidArgument, "data source id is required")
	}

	// Validate IAM credential restrictions in SaaS mode
	if err := s.validateIAMCredentialForSaaS(dataSource); err != nil {
		return err
	}

	// Validate external secret restrictions in SaaS mode
	if err := s.validateExternalSecretForSaaS(dataSource); err != nil {
		return err
	}

	if err := s.validateTLSFilePathForSaaS(dataSource); err != nil {
		return err
	}

	// Refuse an extra connection parameter the engine's driver would refuse.
	engine := instance.Metadata.GetEngine()
	if err := validateExtraConnectionParameters(engine, dataSource.GetExtraConnectionParameters()); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if s.profile.SaaS {
		if err := drivers.ValidateParamsForSaaS(engine, dataSource); err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
	}

	if dataSource.GetExternalSecret() != nil {
		if err := s.licenseService.IsFeatureEnabledForInstance(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_EXTERNAL_SECRET_MANAGER, instance); err != nil {
			return featureAccessError(err)
		}
	}

	return nil
}

func (s *InstanceService) validateIAMCredentialForSaaS(dataSource *storepb.DataSource) error {
	if !s.profile.SaaS {
		return nil
	}

	// Check if using IAM authentication
	iamAuthTypes := map[storepb.DataSource_AuthenticationType]bool{
		storepb.DataSource_GOOGLE_CLOUD_SQL_IAM: true,
		storepb.DataSource_AWS_RDS_IAM:          true,
		storepb.DataSource_AZURE_IAM:            true,
	}

	if !iamAuthTypes[dataSource.GetAuthenticationType()] {
		return nil
	}

	// Check if using default credentials (iam_extension is not set)
	if dataSource.GetIamExtension() == nil {
		return connect.NewError(
			connect.CodeInvalidArgument,
			"default credentials are not allowed in SaaS mode for security. Please provide specific credentials",
		)
	}

	// An IAM extension whose fields are all empty behaves exactly like the
	// default credential chain at connect time (the host's own cloud
	// identity), so reject it for the same reason.
	return validateIAMCredentialNotEmpty(dataSource)
}

func validateIAMCredentialNotEmpty(dataSource *storepb.DataSource) error {
	switch {
	case dataSource.GetAwsCredential() != nil:
		awsCredential := dataSource.GetAwsCredential()
		if awsCredential.GetAccessKeyId() == "" && awsCredential.GetRoleArn() == "" {
			return connect.NewError(
				connect.CodeInvalidArgument,
				"AWS credential requires an access key ID or a role ARN in SaaS mode",
			)
		}
	case dataSource.GetGcpCredential() != nil:
		if dataSource.GetGcpCredential().GetContent() == "" {
			return connect.NewError(
				connect.CodeInvalidArgument,
				"GCP credential content is required in SaaS mode",
			)
		}
	case dataSource.GetAzureCredential() != nil:
		azureCredential := dataSource.GetAzureCredential()
		if azureCredential.GetTenantId() == "" || azureCredential.GetClientId() == "" || azureCredential.GetClientSecret() == "" {
			return connect.NewError(
				connect.CodeInvalidArgument,
				"Azure credential requires tenant ID, client ID, and client secret in SaaS mode",
			)
		}
	default:
	}
	return nil
}

// validateExternalSecretForSaaS blocks external secret credential sources that
// read from the Bytebase host in SaaS mode. The configured secret store URL is
// user-controlled, so resolving a credential from the host environment or
// filesystem would let a tenant exfiltrate host env vars or files to an endpoint
// they own (the resolved value is sent to that URL as the Vault token / AppRole
// secret id).
func (s *InstanceService) validateExternalSecretForSaaS(dataSource *storepb.DataSource) error {
	if !s.profile.SaaS {
		return nil
	}

	externalSecret := dataSource.GetExternalSecret()
	switch externalSecret.GetAuthType() {
	case storepb.DataSourceExternalSecret_TOKEN:
		switch externalSecret.GetTokenType() {
		case storepb.DataSourceExternalSecret_ENVIRONMENT, storepb.DataSourceExternalSecret_FILE:
			return connect.NewError(
				connect.CodeInvalidArgument,
				"environment variable and file token sources are not allowed in SaaS mode for security. Please provide the token directly",
			)
		default:
			return nil
		}
	case storepb.DataSourceExternalSecret_VAULT_APP_ROLE:
		if externalSecret.GetAppRole().GetType() == storepb.DataSourceExternalSecret_AppRoleAuthOption_ENVIRONMENT {
			return connect.NewError(
				connect.CodeInvalidArgument,
				"environment variable secret id is not allowed in SaaS mode for security. Please provide the secret id directly",
			)
		}
		return nil
	default:
		return nil
	}
}

// validateTLSFilePathForSaaS rejects TLS material that would be read from the
// Bytebase host, which SaaS tenants share.
func (s *InstanceService) validateTLSFilePathForSaaS(dataSource *storepb.DataSource) error {
	if !s.profile.SaaS {
		return nil
	}
	if dataSource.GetSslCaPath() != "" || dataSource.GetSslCertPath() != "" || dataSource.GetSslKeyPath() != "" {
		return connect.NewError(
			connect.CodeInvalidArgument,
			"certificate and key file paths are not allowed in SaaS mode for security. Please provide the certificate or key content directly",
		)
	}
	return nil
}

// UpdateInstance updates an instance.
func (s *InstanceService) UpdateInstance(ctx context.Context, req *v1pb.UpdateInstanceRequest) (*v1pb.Instance, error) {
	if req.Instance == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "instance must be set")
	}
	if req.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update_mask must be set")
	}

	instance, err := getInstanceMessage(ctx, s.store, req.Instance.Name)
	if err != nil {
		if strings.Contains(err.Error(), "not found") && req.AllowMissing {
			if err := createAsConfirmed(ctx); err != nil {
				return nil, err
			}
			// When allow_missing is true and instance doesn't exist, create a new one
			projectID, instanceID, ierr := common.GetInstanceResourceName(req.Instance.Name)
			if ierr != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, ierr.Error()).WithCause(ierr)
			}

			return s.CreateInstance(ctx, &v1pb.CreateInstanceRequest{
				InstanceId: instanceID,
				Instance:   req.Instance,
				Parent:     instanceCollectionParent(projectID),
			})
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if instance.Deleted {
		return nil, connect.Errorf(connect.CodeNotFound, "instance %q has been deleted", req.Instance.Name)
	}

	metadata := proto.CloneOf(instance.Metadata)
	// Read here, since the check of the stored instance runs inside the write.
	unified := mcpSession(ctx) && s.licenseService.IsUnifiedInstanceLicense(ctx, common.GetWorkspaceIDFromContext(ctx))
	patch := &store.UpdateInstanceMessage{
		ResourceID: &instance.ResourceID,
		Workspace:  instance.Workspace,
		Metadata:   metadata,
		ValidateReplaced: updateAsConfirmed(ctx, req.UpdateMask.Paths, func(previous *store.InstanceMessage) proto.Message {
			return convertToV1Instance(previous, unified || previous.Metadata.GetActivation())
		}),
	}
	updateSyncInterval := false
	for _, path := range req.UpdateMask.Paths {
		switch path {
		case "title":
			patch.Metadata.Title = req.Instance.Title
		case "environment":
			if req.Instance.Environment == nil || *req.Instance.Environment == "" {
				// Clear the environment if null or empty string is provided
				patch.EnvironmentID = new("")
			} else {
				envID, err := common.GetEnvironmentID(*req.Instance.Environment)
				if err != nil {
					return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
				}
				if err := s.checkEnvironmentExists(ctx, common.GetWorkspaceIDFromContext(ctx), envID); err != nil {
					return nil, err
				}
				patch.EnvironmentID = &envID
			}
		case "external_link":
			patch.Metadata.ExternalLink = req.Instance.ExternalLink
		case "data_sources":
			dataSources, err := convertV1DataSources(req.Instance.DataSources)
			if err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
			}
			if err := retainStoredKeytabs(dataSources, instance.Metadata.GetDataSources()); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
			}
			normalizeGCPDataSources(instance.Metadata.GetEngine(), dataSources)
			for _, ds := range dataSources {
				if err := validateAndSanitizeDataSourceTLS(ds); err != nil {
					return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
				}
			}
			if err := s.checkInstanceDataSources(ctx, instance, dataSources); err != nil {
				return nil, err
			}
			patch.Metadata.DataSources = dataSources
		case "vendor":
			patch.Metadata.Vendor = storepb.Vendor(req.Instance.Vendor)
		case "activation":
			patch.Metadata.Activation = req.Instance.Activation
		case "sync_interval":
			updateSyncInterval = true
			patch.Metadata.SyncInterval = req.Instance.SyncInterval
		case "sync_databases":
			patch.Metadata.SyncDatabases = convertToStoreSyncDatabases(req.Instance.SyncDatabases)
		case "labels":
			if err := validateLabels(req.Instance.Labels); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
			}
			patch.Metadata.Labels = req.Instance.Labels
		default:
			return nil, connect.Errorf(connect.CodeInvalidArgument, `unsupported update_mask "%s"`, path)
		}
	}

	if err := validateInstanceVendor(patch.Metadata); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	// Check feature gates after all fields are processed so that activation
	// changes in the same request are visible to the license check.
	if updateSyncInterval {
		patchedInstance := *instance
		patchedInstance.Metadata = patch.Metadata
		if err := s.licenseService.IsFeatureEnabledForInstance(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_CUSTOM_INSTANCE_SYNC_TIME, &patchedInstance); err != nil {
			return nil, featureAccessError(err)
		}
	}

	ins, err := s.store.UpdateInstance(ctx, patch)
	if err != nil {
		return nil, instanceWriteError(err)
	}
	result := s.convertToV1Instance(ctx, ins)
	return result, nil
}

// DeleteInstance deletes an instance.
func (s *InstanceService) DeleteInstance(ctx context.Context, req *v1pb.DeleteInstanceRequest) (*emptypb.Empty, error) {
	instance, err := getInstanceMessageForLifecycle(ctx, s.store, req.Name)
	if err != nil {
		return nil, err
	}
	if req.Force && instance.ProjectID != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "force deletion is only supported for workspace instances")
	}

	// Handle purge (hard delete) of soft-deleted instance
	if req.Purge {
		// Following AIP-165, purge only works on already soft-deleted instances
		if !instance.Deleted {
			return nil, connect.Errorf(connect.CodeFailedPrecondition, "instance %q must be archived before it can be deleted", req.Name)
		}

		if err := endOfChecks(ctx); err != nil {
			return nil, err
		}
		// Permanently delete the instance and all related resources
		if err := s.store.DeleteInstance(ctx, instance.Workspace, instance.ResourceID); err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to purge instance: %v", err).WithCause(err)
		}

		return &emptypb.Empty{}, nil
	}

	// Regular soft delete flow. Already archived instances still pass through
	// the lifecycle guard so legacy active task runs are reported consistently.
	alreadyDeleted := instance.Deleted
	var moveDatabasesToProjectID *string
	if !alreadyDeleted && instance.ProjectID == nil {
		if req.Force {
			defaultProjectID, err := s.store.GetDefaultProjectID(ctx, common.GetWorkspaceIDFromContext(ctx))
			if err != nil {
				return nil, connect.Errorf(connect.CodeInternal, "failed to get default project ID: %v", err).WithCause(err)
			}
			moveDatabasesToProjectID = &defaultProjectID
		} else {
			databases, err := s.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: common.GetWorkspaceIDFromContext(ctx), InstanceID: &instance.ResourceID})
			if err != nil {
				return nil, err
			}
			var databaseNames []string
			for _, database := range databases {
				if !common.IsDefaultProject(common.GetWorkspaceIDFromContext(ctx), database.ProjectID) {
					databaseNames = append(databaseNames, database.DatabaseName)
				}
			}
			if len(databaseNames) > 0 {
				return nil, connect.NewError(connect.CodeFailedPrecondition, "all databases should be transferred to the unassigned project before deleting the instance")
			}
		}
	}

	patch := &store.UpdateInstanceMessage{
		ResourceID:               &instance.ResourceID,
		Workspace:                instance.Workspace,
		Deleted:                  &deletePatch,
		MoveDatabasesToProjectID: moveDatabasesToProjectID,
	}
	if instance.ProjectID == nil {
		metadata := proto.CloneOf(instance.Metadata)
		metadata.Activation = false
		patch.Metadata = metadata
	}
	if _, err := s.store.UpdateInstance(ctx, patch); err != nil {
		if common.ErrorCode(err) == common.Conflict {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error()).WithCause(err)
		}
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}

	// Handle sample instance deletion if applicable
	if !alreadyDeleted && s.sampleManager != nil {
		if err := s.sampleManager.HandleInstanceLifecycle(ctx, common.GetWorkspaceIDFromContext(ctx), instance.ResourceID, true); err != nil {
			slog.Warn("failed to handle sample instance deletion", log.BBError(err), slog.String("instance", instance.ResourceID))
		}
	}

	return &emptypb.Empty{}, nil
}

// UndeleteInstance undeletes an instance.
func (s *InstanceService) UndeleteInstance(ctx context.Context, req *v1pb.UndeleteInstanceRequest) (*v1pb.Instance, error) {
	instance, err := getInstanceMessageForLifecycle(ctx, s.store, req.Name)
	if err != nil {
		return nil, err
	}
	// Idempotent: if already active, return the instance
	if !instance.Deleted {
		result := s.convertToV1Instance(ctx, instance)
		return result, nil
	}
	if s.sampleManager != nil {
		if err := s.sampleManager.ValidateInstanceRestore(ctx, instance.Workspace, instance.ResourceID); err != nil {
			return nil, sampleProjectInstanceConnectError(err)
		}
	}
	activeTaskRunCount, err := s.store.GetActiveTaskRunCountForInstance(ctx, instance.ResourceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if activeTaskRunCount > 0 {
		return nil, connect.Errorf(connect.CodeFailedPrecondition, "instance %s has %d active task run(s); cancel them or wait for them to finish before restoring", instance.ResourceID, activeTaskRunCount)
	}

	ins, err := s.store.UpdateInstance(ctx, &store.UpdateInstanceMessage{
		ResourceID: &instance.ResourceID,
		Workspace:  instance.Workspace,
		Deleted:    &undeletePatch,
	})
	if err != nil {
		if common.ErrorCode(err) == common.Conflict {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error()).WithCause(err)
		}
		return nil, instanceWriteError(err)
	}

	// Handle sample instance undelete (restart) if applicable
	if s.sampleManager != nil {
		if err := s.sampleManager.HandleInstanceLifecycle(ctx, ins.Workspace, ins.ResourceID, false); err != nil {
			slog.Warn("failed to handle sample instance undelete", log.BBError(err), slog.String("instance", ins.ResourceID))
		}
	}

	result := s.convertToV1Instance(ctx, ins)
	return result, nil
}

// SyncInstance syncs the instance.
func (s *InstanceService) SyncInstance(ctx context.Context, req *v1pb.SyncInstanceRequest) (*v1pb.SyncInstanceResponse, error) {
	instance, err := getInstanceMessage(ctx, s.store, req.Name)
	if err != nil {
		return nil, err
	}
	if instance.Deleted {
		return nil, connect.Errorf(connect.CodeNotFound, "instance %q has been deleted", req.Name)
	}

	updatedInstance, allDatabases, newDatabases, err := s.schemaSyncer.SyncInstance(ctx, instance)
	if err != nil {
		return nil, err
	}
	if req.EnableFullSync {
		// Sync all databases in the instance asynchronously.
		s.schemaSyncer.SyncAllDatabases(ctx, updatedInstance)
	} else {
		s.schemaSyncer.SyncDatabasesAsync(newDatabases)
	}

	response := &v1pb.SyncInstanceResponse{}
	for _, database := range allDatabases {
		response.Databases = append(response.Databases, database.Name)
	}
	return response, nil
}

// BatchSyncInstances syncs multiple instances. A failed instance does not stop
// the others; the returned error names every instance that failed.
func (s *InstanceService) BatchSyncInstances(ctx context.Context, req *v1pb.BatchSyncInstancesRequest) (*v1pb.BatchSyncInstancesResponse, error) {
	names := make([]string, 0, len(req.Requests))
	for _, request := range req.Requests {
		names = append(names, request.Name)
	}
	instances, err := s.getInstanceCollection(ctx, req.Parent, names)
	if err != nil {
		return nil, err
	}

	wp := pool.New().WithErrors().WithMaxGoroutines(batchSyncInstancesConcurrency)
	for i, instance := range instances {
		wp.Go(func() error {
			updatedInstance, _, newDatabases, err := s.schemaSyncer.SyncInstance(ctx, instance)
			if err != nil {
				return errors.Wrapf(err, "failed to sync %s", names[i])
			}
			if req.Requests[i].EnableFullSync {
				// Sync all databases in the instance asynchronously.
				s.schemaSyncer.SyncAllDatabases(ctx, updatedInstance)
			} else {
				s.schemaSyncer.SyncDatabasesAsync(newDatabases)
			}
			return nil
		})
	}
	if err := wp.Wait(); err != nil {
		return nil, partlyDone(ctx, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err), "the instances it does not name were synced")
	}
	return &v1pb.BatchSyncInstancesResponse{}, nil
}

// BatchUpdateInstances update multiple instances.
func (s *InstanceService) BatchUpdateInstances(ctx context.Context, req *v1pb.BatchUpdateInstancesRequest) (*v1pb.BatchUpdateInstancesResponse, error) {
	projectID, err := s.getProjectInstanceParent(ctx, req.Parent)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, updateReq := range req.GetRequests() {
		name := updateReq.GetInstance().GetName()
		names = append(names, name)
		instanceProjectID, _, err := common.GetInstanceResourceName(name)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		if (projectID == nil) != (instanceProjectID == nil) || projectID != nil && *projectID != *instanceProjectID {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "instance %q is not in its requested collection", name)
		}
	}
	getInstance, err := newInstanceLookup(ctx, s.store, names)
	if err != nil {
		return nil, err
	}
	// A checked batch names each instance once.
	var growth []store.InstanceGrowth
	for _, updateReq := range req.GetRequests() {
		name := updateReq.GetInstance().GetName()
		instance, err := getInstance(name)
		if err != nil {
			if connect.CodeOf(err) == connect.CodeNotFound && updateReq.AllowMissing {
				growth = append(growth, instanceGrowth(nil, updateReq))
				continue
			}
			return nil, err
		}
		if instance.Deleted {
			return nil, connect.Errorf(connect.CodeNotFound, "instance %q has been deleted", name)
		}
		growth = append(growth, instanceGrowth(instance, updateReq))
	}
	if checkingOnly(ctx) {
		// Each item is saved, and checked, by itself.
		if err := s.store.CheckInstanceGrowth(ctx, common.GetWorkspaceIDFromContext(ctx), growth...); err != nil {
			return nil, instanceWriteError(err)
		}
	}
	response := &v1pb.BatchUpdateInstancesResponse{}
	for i, updateReq := range req.GetRequests() {
		updated, err := s.UpdateInstance(withConfirmedItem(ctx, i), updateReq)
		if err != nil {
			return nil, savedItems(ctx, err, i, len(req.GetRequests()))
		}
		response.Instances = append(response.Instances, updated)
	}
	return response, nil
}

// instanceGrowth is what an update adds to a workspace's instances. stored is
// nil for one that creates its instance.
func instanceGrowth(stored *store.InstanceMessage, update *v1pb.UpdateInstanceRequest) store.InstanceGrowth {
	var growth store.InstanceGrowth
	before := stored != nil && stored.Metadata.GetActivation()
	after := before
	if stored == nil {
		growth.Count = 1
	}
	if stored == nil || slices.Contains(update.GetUpdateMask().GetPaths(), "activation") {
		after = update.GetInstance().GetActivation()
	}
	switch {
	case after && !before:
		growth.Activated = 1
	case before && !after:
		growth.Activated = -1
	default:
	}
	return growth
}

// AddDataSource adds a data source to an instance.
func (s *InstanceService) AddDataSource(ctx context.Context, req *v1pb.AddDataSourceRequest) (*v1pb.Instance, error) {
	if req.DataSource == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "data sources is required")
	}
	// We only support add RO type datasouce to instance now, see more details in instance_service.proto.
	if req.DataSource.Type != v1pb.DataSourceType_READ_ONLY {
		return nil, connect.NewError(connect.CodeInvalidArgument, "only support adding read-only data source")
	}

	dataSource, err := convertV1DataSource(req.DataSource)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "failed to convert data source")
	}

	instance, err := getInstanceMessage(ctx, s.store, req.Name)
	if err != nil {
		return nil, err
	}
	if instance.Deleted {
		return nil, connect.Errorf(connect.CodeNotFound, "instance %q has been deleted", req.Name)
	}
	normalizeGCPDataSources(instance.Metadata.GetEngine(), []*storepb.DataSource{dataSource})
	for _, ds := range instance.Metadata.GetDataSources() {
		if ds.GetId() == req.DataSource.Id {
			return nil, connect.NewError(connect.CodeNotFound, "data source already exists with the same name")
		}
	}
	if err := s.checkDataSource(ctx, instance, dataSource); err != nil {
		return nil, err
	}
	if err := validateAndSanitizeDataSourceTLS(dataSource); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	metadata := proto.CloneOf(instance.Metadata)
	metadata.DataSources = append(metadata.DataSources, dataSource)
	if err := validateInstanceVendor(metadata); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if err := s.checkInstanceDataSources(ctx, instance, metadata.GetDataSources()); err != nil {
		return nil, err
	}

	if err := s.licenseService.IsFeatureEnabledForInstance(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_INSTANCE_READ_ONLY_CONNECTION, instance); err != nil {
		return nil, featureAccessError(err)
	}

	// Test connection.
	if req.ValidateOnly {
		if err := s.checkAndLogInstanceConnection(ctx, v1connect.InstanceServiceAddDataSourceProcedure, instance, dataSource); err != nil {
			return nil, err
		}
		result := s.convertToV1Instance(ctx, instanceWithMetadata(instance, metadata))
		return result, nil
	}

	if dataSource.GetType() != storepb.DataSourceType_READ_ONLY {
		return nil, connect.NewError(connect.CodeInvalidArgument, "only read-only data source can be added")
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	instance, err = s.store.UpdateInstance(ctx, &store.UpdateInstanceMessage{
		ResourceID: &instance.ResourceID,
		Workspace:  instance.Workspace,
		Metadata:   metadata,
	})
	if err != nil {
		return nil, instanceWriteError(err)
	}

	result := s.convertToV1Instance(ctx, instance)
	return result, nil
}

// UpdateDataSource updates a data source of an instance.
func (s *InstanceService) UpdateDataSource(ctx context.Context, req *v1pb.UpdateDataSourceRequest) (*v1pb.Instance, error) {
	if req.DataSource == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "datasource is required")
	}
	if req.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update_mask must be set")
	}

	instance, err := getInstanceMessage(ctx, s.store, req.Name)
	if err != nil {
		return nil, err
	}
	if instance.Deleted {
		return nil, connect.Errorf(connect.CodeNotFound, "instance %q has been deleted", req.Name)
	}
	metadata := proto.CloneOf(instance.Metadata)
	var dataSource *storepb.DataSource
	for _, ds := range metadata.GetDataSources() {
		if ds.GetId() == req.DataSource.Id {
			dataSource = ds
			break
		}
	}
	if dataSource == nil {
		if req.AllowMissing {
			if err := createAsConfirmed(ctx); err != nil {
				return nil, err
			}
			return s.AddDataSource(ctx, &v1pb.AddDataSourceRequest{
				Name:         req.Name,
				DataSource:   req.DataSource,
				ValidateOnly: req.ValidateOnly,
			})
		}
		return nil, connect.Errorf(connect.CodeNotFound, `cannot found data source "%s"`, req.DataSource.Id)
	}

	if dataSource.GetType() == storepb.DataSourceType_READ_ONLY {
		if err := s.licenseService.IsFeatureEnabledForInstance(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_INSTANCE_READ_ONLY_CONNECTION, instance); err != nil {
			return nil, featureAccessError(err)
		}
	}

	// dataSource points into the cloned metadata and is patched in place below,
	// so keep the pre-image: keytab retention compares the whole merged result
	// against it, which the mask loop cannot do while it is still running.
	storedDataSource := proto.CloneOf(dataSource)

	// Then drop the stored keytab off the value being patched. Only the
	// sasl_config path writes one, so after the loop a keytab is present iff
	// THIS request supplied it — which is what retention has to decide on.
	// Left in place, a mask that never names sasl_config would carry the
	// stored keytab through untouched and retention would read it as supplied,
	// letting update_mask=["host"] alone move it to the caller's address.
	if krb := dataSource.GetSaslConfig().GetKrbConfig(); krb != nil {
		krb.Keytab = nil
	}

	if err := applyDataSourceUpdateMask(dataSource, req.DataSource, req.UpdateMask.Paths); err != nil {
		return nil, err
	}

	// Run on the merged result, not inside the mask loop: whether the keytab
	// may be inherited depends on the destination the request ends at, and the
	// paths that move it can be applied after sasl_config.
	if err := retainStoredKeytabOnEmptyUpdate(dataSource, storedDataSource); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	clearDataSourceAuthentication(dataSource)
	normalizeGCPDataSources(instance.Metadata.GetEngine(), []*storepb.DataSource{dataSource})
	if err := validateAndSanitizeDataSourceTLS(dataSource); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	// Validate the merged result so untouched stored credentials keep passing:
	// the create-path SaaS checks never run for updates, which would otherwise
	// let an update strip an IAM credential down to the default chain.
	if err := s.validateIAMCredentialForSaaS(dataSource); err != nil {
		return nil, err
	}

	if err := validateInstanceVendor(metadata); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if err := s.checkInstanceDataSources(ctx, instance, metadata.GetDataSources()); err != nil {
		return nil, err
	}

	// Test connection.
	if req.ValidateOnly {
		if err := s.checkAndLogInstanceConnection(ctx, v1connect.InstanceServiceUpdateDataSourceProcedure, instance, dataSource); err != nil {
			return nil, err
		}
		result := s.convertToV1Instance(ctx, instanceWithMetadata(instance, metadata))
		return result, nil
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	instance, err = s.store.UpdateInstance(ctx, &store.UpdateInstanceMessage{
		ResourceID:       &instance.ResourceID,
		Workspace:        instance.Workspace,
		Metadata:         metadata,
		ValidateReplaced: updateAsConfirmed(ctx, req.UpdateMask.Paths, storedDataSourceIn(req.DataSource.Id)),
	})
	if err != nil {
		return nil, instanceWriteError(err)
	}
	result := s.convertToV1Instance(ctx, instance)
	return result, nil
}

// storedDataSourceIn returns a data source of an instance by ID, or nil.
func storedDataSourceIn(id string) func(*store.InstanceMessage) proto.Message {
	return func(instance *store.InstanceMessage) proto.Message {
		for _, dataSource := range convertDataSources(instance.Metadata.GetDataSources()) {
			if dataSource.GetId() == id {
				return dataSource
			}
		}
		return nil
	}
}

// applyDataSourceUpdateMask patches dataSource in place with the fields the
// mask names. It is the whole of what update_mask means for a data source, and
// it is pure so it can be exercised without a store.
func applyDataSourceUpdateMask(dataSource *storepb.DataSource, src *v1pb.DataSource, paths []string) error {
	// The authentication type the merged result will end at: the stored one
	// unless this request masks it. Resolved before the loop so a credential
	// path validates the same way whichever order the paths arrive in.
	effectiveAuthType := dataSource.GetAuthenticationType()
	if slices.Contains(paths, "authentication_type") {
		effectiveAuthType = convertV1AuthenticationType(src.AuthenticationType)
	}

	for _, path := range paths {
		switch path {
		case "username":
			dataSource.Username = src.Username
		case "password":
			dataSource.Password = src.Password
		case "ssl_ca":
			dataSource.SslCa = src.SslCa
		case "ssl_ca_path":
			dataSource.SslCaPath = src.SslCaPath
		case "ssl_cert":
			dataSource.SslCert = src.SslCert
		case "ssl_cert_path":
			dataSource.SslCertPath = src.SslCertPath
		case "ssl_key":
			dataSource.SslKey = src.SslKey
		case "ssl_key_path":
			dataSource.SslKeyPath = src.SslKeyPath
		case "host":
			dataSource.Host = src.Host
		case "port":
			dataSource.Port = src.Port
		case "database":
			dataSource.Database = src.Database
		case "srv":
			dataSource.Srv = src.Srv
		case "authentication_database":
			dataSource.AuthenticationDatabase = src.AuthenticationDatabase
		case "sid":
			dataSource.Sid = src.Sid
		case "service_name":
			dataSource.ServiceName = src.ServiceName
		case "ssh_host":
			dataSource.SshHost = src.SshHost
		case "ssh_port":
			dataSource.SshPort = src.SshPort
		case "ssh_user":
			dataSource.SshUser = src.SshUser
		case "ssh_password":
			dataSource.SshPassword = src.SshPassword
		case "ssh_private_key":
			dataSource.SshPrivateKey = src.SshPrivateKey
		case "authentication_private_key":
			dataSource.AuthenticationPrivateKey = src.AuthenticationPrivateKey
		case "authentication_private_key_passphrase":
			dataSource.AuthenticationPrivateKeyPassphrase = src.AuthenticationPrivateKeyPassphrase
		case "external_secret":
			externalSecret, err := convertV1DataSourceExternalSecret(src.ExternalSecret)
			if err != nil {
				return err
			}
			dataSource.ExternalSecret = externalSecret
		case "sasl_config":
			dataSource.SaslConfig = convertV1DataSourceSaslConfig(src.SaslConfig)
		case "authentication_type":
			dataSource.AuthenticationType = convertV1AuthenticationType(src.AuthenticationType)
		case "additional_addresses":
			dataSource.AdditionalAddresses = convertAdditionalAddresses(src.AdditionalAddresses)
		case "replica_set":
			dataSource.ReplicaSet = src.ReplicaSet
		case "direct_connection":
			dataSource.DirectConnection = src.DirectConnection
		case "region":
			dataSource.Region = src.Region
		case "warehouse_id":
			dataSource.WarehouseId = src.WarehouseId
		case "use_ssl":
			dataSource.UseSsl = src.UseSsl
		case "verify_tls_certificate":
			dataSource.VerifyTlsCertificate = src.VerifyTlsCertificate
		case "redis_type":
			dataSource.RedisType = convertV1RedisType(src.RedisType)
		case "cloud_sql_ip_type":
			dataSource.CloudSqlIpType = convertV1CloudSQLIPType(src.CloudSqlIpType)
		case "master_name":
			dataSource.MasterName = src.MasterName
		case "master_username":
			dataSource.MasterUsername = src.MasterUsername
		case "master_password":
			dataSource.MasterPassword = src.MasterPassword
		case "extra_connection_parameters":
			dataSource.ExtraConnectionParameters = src.ExtraConnectionParameters
		case "project_id":
			dataSource.ProjectId = src.ProjectId
		case "instance_id":
			dataSource.InstanceId = src.InstanceId
		case "azure_credential", "aws_credential", "gcp_credential":
			// Dispatch on the mask path, never on the request's
			// authentication_type: an unset one used to fall through an empty
			// branch, so rotating a leaked credential returned 200 and wrote
			// nothing, and a mismatched one wrote a different credential than
			// the mask named while moving authentication_type itself.
			if want := credentialPathAuthType[path]; want != effectiveAuthType {
				return connect.Errorf(connect.CodeInvalidArgument,
					`update_mask %q requires authentication_type %q, but the data source resolves to %q`,
					path, want, effectiveAuthType)
			}
			applyIAMCredential(dataSource, effectiveAuthType, src)
		default:
			return connect.Errorf(connect.CodeInvalidArgument, `unsupported update_mask "%s"`, path)
		}
	}

	return nil
}

// credentialPathAuthType maps each IAM credential mask path to the single
// authentication type that owns it.
var credentialPathAuthType = map[string]storepb.DataSource_AuthenticationType{
	"azure_credential": storepb.DataSource_AZURE_IAM,
	"aws_credential":   storepb.DataSource_AWS_RDS_IAM,
	"gcp_credential":   storepb.DataSource_GOOGLE_CLOUD_SQL_IAM,
}

// applyIAMCredential writes the one credential authType owns. An absent
// credential clears the extension, which is what a mask that names the field
// with no value means.
func applyIAMCredential(dataSource *storepb.DataSource, authType storepb.DataSource_AuthenticationType, src *v1pb.DataSource) {
	switch authType {
	case storepb.DataSource_AZURE_IAM:
		azureCredential := src.GetAzureCredential()
		if azureCredential == nil {
			dataSource.IamExtension = nil
			return
		}
		dataSource.IamExtension = &storepb.DataSource_AzureCredential_{
			AzureCredential: &storepb.DataSource_AzureCredential{
				TenantId:     azureCredential.TenantId,
				ClientId:     azureCredential.ClientId,
				ClientSecret: azureCredential.ClientSecret,
			},
		}
	case storepb.DataSource_AWS_RDS_IAM:
		awsCredential := src.GetAwsCredential()
		if awsCredential == nil {
			dataSource.IamExtension = nil
			return
		}
		dataSource.IamExtension = &storepb.DataSource_AwsCredential{
			AwsCredential: &storepb.DataSource_AWSCredential{
				AccessKeyId:     awsCredential.AccessKeyId,
				SecretAccessKey: awsCredential.SecretAccessKey,
				SessionToken:    awsCredential.SessionToken,
				RoleArn:         awsCredential.RoleArn,
				ExternalId:      awsCredential.ExternalId,
			},
		}
	case storepb.DataSource_GOOGLE_CLOUD_SQL_IAM:
		gcpCredential := src.GetGcpCredential()
		if gcpCredential == nil {
			dataSource.IamExtension = nil
			return
		}
		dataSource.IamExtension = &storepb.DataSource_GcpCredential{
			GcpCredential: &storepb.DataSource_GCPCredential{
				Content: gcpCredential.Content,
			},
		}
	default:
	}
}

// RemoveDataSource removes a data source to an instance.
func (s *InstanceService) RemoveDataSource(ctx context.Context, req *v1pb.RemoveDataSourceRequest) (*v1pb.Instance, error) {
	if req.DataSource == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "data sources is required")
	}

	instance, err := getInstanceMessage(ctx, s.store, req.Name)
	if err != nil {
		return nil, err
	}
	if instance.Deleted {
		return nil, connect.Errorf(connect.CodeNotFound, "instance %q has been deleted", req.Name)
	}

	metadata := proto.CloneOf(instance.Metadata)
	var updatedDataSources []*storepb.DataSource
	var dataSource *storepb.DataSource
	for _, ds := range instance.Metadata.GetDataSources() {
		if ds.GetId() == req.DataSource.Id {
			dataSource = ds
		} else {
			updatedDataSources = append(updatedDataSources, ds)
		}
	}
	if dataSource == nil {
		return nil, connect.NewError(connect.CodeNotFound, "data source not found")
	}

	// We only support remove RO type datasource to instance now, see more details in instance_service.proto.
	if dataSource.GetType() != storepb.DataSourceType_READ_ONLY {
		return nil, connect.NewError(connect.CodeInvalidArgument, "only support remove read-only data source")
	}

	metadata.DataSources = updatedDataSources
	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	instance, err = s.store.UpdateInstance(ctx, &store.UpdateInstanceMessage{
		ResourceID: &instance.ResourceID,
		Workspace:  instance.Workspace,
		Metadata:   metadata,
	})
	if err != nil {
		return nil, instanceWriteError(err)
	}

	result := s.convertToV1Instance(ctx, instance)
	return result, nil
}

func getInstanceMessage(ctx context.Context, stores *store.Store, name string) (*store.InstanceMessage, error) {
	return getInstanceMessageWithArchivedProject(ctx, stores, name, false)
}

func getInstanceMessageForLifecycle(ctx context.Context, stores *store.Store, name string) (*store.InstanceMessage, error) {
	return getInstanceMessageWithArchivedProject(ctx, stores, name, true)
}

func getInstanceMessageWithArchivedProject(ctx context.Context, stores *store.Store, name string, allowArchivedProject bool) (*store.InstanceMessage, error) {
	projectID, instanceID, err := common.GetInstanceResourceName(name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	find := &store.FindInstanceMessage{
		Workspace:     common.GetWorkspaceIDFromContext(ctx),
		ResourceID:    &instanceID,
		ProjectID:     projectID,
		WorkspaceOnly: projectID == nil,
	}
	instance, err := stores.GetInstance(ctx, find)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if instance == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "instance %q not found", name)
	}
	if !allowArchivedProject {
		if err := ensureProjectInstanceIsActive(ctx, stores, instance); err != nil {
			return nil, err
		}
	}

	return instance, nil
}

// newInstanceLookup reads the named instances in two queries and returns a
// function that gets one of them as getInstanceMessage does.
func newInstanceLookup(ctx context.Context, stores *store.Store, names []string) (func(name string) (*store.InstanceMessage, error), error) {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	instanceIDs := []string{}
	for _, name := range names {
		if _, instanceID, err := common.GetInstanceResourceName(name); err == nil {
			instanceIDs = append(instanceIDs, instanceID)
		}
	}
	instanceByID := make(map[string]*store.InstanceMessage, len(instanceIDs))
	var projectIDs []string
	if len(instanceIDs) > 0 {
		instances, err := stores.ListInstances(ctx, &store.FindInstanceMessage{Workspace: workspaceID, ResourceIDs: &instanceIDs, ShowDeleted: true})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
		}
		for _, instance := range instances {
			instanceByID[instance.ResourceID] = instance
			if instance.ProjectID != nil {
				projectIDs = append(projectIDs, *instance.ProjectID)
			}
		}
	}
	activeProjects, err := stores.ListActiveProjectIDs(ctx, workspaceID, common.Uniq(projectIDs))
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get instance project: %v", err).WithCause(err)
	}

	return func(name string) (*store.InstanceMessage, error) {
		projectID, instanceID, err := common.GetInstanceResourceName(name)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		instance := instanceByID[instanceID]
		if instance == nil || validateInstanceOwner(projectID, instanceID, instance.ProjectID) != nil {
			return nil, connect.Errorf(connect.CodeNotFound, "instance %q not found", name)
		}
		if projectID != nil && !activeProjects[*projectID] {
			return nil, connect.Errorf(connect.CodeNotFound, "project %q not found", *projectID)
		}
		return instance, nil
	}, nil
}

func ensureProjectInstanceIsActive(ctx context.Context, stores *store.Store, instance *store.InstanceMessage) error {
	if instance.ProjectID == nil {
		return nil
	}
	return ensureProjectIsActive(ctx, stores, *instance.ProjectID)
}

func ensureProjectIsActive(ctx context.Context, stores *store.Store, projectID string) error {
	project, err := stores.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectID,
	})
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to get instance project: %v", err).WithCause(err)
	}
	if project == nil || project.Deleted {
		return connect.Errorf(connect.CodeNotFound, "project %q not found", projectID)
	}
	return nil
}

func instanceCollectionParent(projectID *string) *string {
	if projectID == nil {
		return nil
	}
	return new(common.FormatProject(*projectID))
}

func (s *InstanceService) getInstanceCollection(ctx context.Context, parent *string, names []string) ([]*store.InstanceMessage, error) {
	projectID, err := s.getProjectInstanceParent(ctx, parent)
	if err != nil {
		return nil, err
	}
	getInstance, err := newInstanceLookup(ctx, s.store, names)
	if err != nil {
		return nil, err
	}
	instances := make([]*store.InstanceMessage, 0, len(names))
	for _, name := range names {
		instance, err := getInstance(name)
		if err != nil {
			return nil, err
		}
		if instance.Deleted {
			return nil, connect.Errorf(connect.CodeNotFound, "instance %q has been deleted", name)
		}
		if (projectID == nil) != (instance.ProjectID == nil) || projectID != nil && *projectID != *instance.ProjectID {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "instance %q is not in its requested collection", name)
		}
		instances = append(instances, instance)
	}
	return instances, nil
}

// buildInstanceName builds an instance name in its owner collection.
func buildInstanceName(instanceID string, projectID *string) string {
	if projectID != nil {
		return common.FormatProjectInstance(*projectID, instanceID)
	}
	return common.FormatInstance(instanceID)
}

// buildEnvironmentName builds the environment name with the given environment ID.
func buildEnvironmentName(environmentID *string) *string {
	if environmentID == nil || *environmentID == "" {
		return nil
	}
	return new(common.FormatEnvironment(*environmentID))
}

// validateExtraConnectionParameters refuses a parameter the engine's driver
// would fail to connect with, such as a security risk.
func validateExtraConnectionParameters(engine storepb.Engine, params map[string]string) error {
	if validator, ok := drivers.Capability[omnidriver.ParamsValidator](engine); ok {
		return validator.ValidateParams(params)
	}
	return nil
}

func instanceWriteError(err error) error {
	if mapped := capacityError(err); mapped != nil {
		return mapped
	}
	return storeUpdateError(err, func(err error) error { return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err) })
}
