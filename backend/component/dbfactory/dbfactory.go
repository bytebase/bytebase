// Package dbfactory includes the database driver factory.
package dbfactory

import (
	"context"
	"errors"

	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	secretlib "github.com/bytebase/bytebase/backend/component/secret"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/drivers"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// DBFactory is the factory for building database driver.
type DBFactory struct {
	store          *store.Store
	licenseService *enterprise.LicenseService
	// OpenDriver opens an engine's driver; tests replace it with a fake.
	OpenDriver func(ctx context.Context, engine storepb.Engine, config db.ConnectionConfig) (db.Driver, error)
}

// New creates a new database driver factory.
func New(store *store.Store, licenseService *enterprise.LicenseService) *DBFactory {
	return &DBFactory{
		store:          store,
		licenseService: licenseService,
		OpenDriver:     drivers.Open,
	}
}

// GetAdminDatabaseDriver gets the admin database driver using the instance's admin data source.
// Upon successful return, caller must call driver.Close(). Otherwise, it will leak the database connection.
func (d *DBFactory) GetAdminDatabaseDriver(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, connectionContext db.ConnectionContext) (db.Driver, error) {
	dataSource := utils.DataSourceFromInstanceWithType(instance, storepb.DataSourceType_ADMIN)
	if dataSource == nil {
		return nil, common.Errorf(common.Internal, "admin data source not found for instance %q", instance.ResourceID)
	}
	if database != nil {
		connectionContext.DatabaseName = database.DatabaseName
	}
	return d.GetDataSourceDriver(ctx, instance, dataSource, connectionContext)
}

// GetDataSourceDriver returns the database driver for a data source.
func (d *DBFactory) GetDataSourceDriver(ctx context.Context, instance *store.InstanceMessage, dataSource *storepb.DataSource, connectionContext db.ConnectionContext) (db.Driver, error) {
	password, err := d.resolvePassword(ctx, instance, dataSource, false)
	if err != nil {
		return nil, err
	}
	connectionContext.InstanceID = instance.ResourceID
	connectionContext.EngineVersion = instance.Metadata.GetVersion()
	connectionContext.Vendor = instance.Metadata.GetVendor()

	resolvedDataSource, err := db.ResolveTLSMaterial(dataSource)
	if err != nil {
		return nil, err
	}

	return d.OpenDriver(ctx, instance.Metadata.GetEngine(), db.ConnectionConfig{
		DataSource:        resolvedDataSource,
		ConnectionContext: connectionContext,
		Password:          password,
	})
}

// GetGhostAdminDataSource resolves credentials for gh-ost's independent connection.
func (d *DBFactory) GetGhostAdminDataSource(ctx context.Context, instance *store.InstanceMessage) (*storepb.DataSource, error) {
	source := utils.DataSourceFromInstanceWithType(instance, storepb.DataSourceType_ADMIN)
	if source == nil {
		return nil, common.Errorf(common.Internal, "admin data source not found for instance %q", instance.ResourceID)
	}
	if source.GetExternalSecret() == nil {
		return source, nil
	}
	password, err := d.resolvePassword(ctx, instance, source, true)
	if err != nil {
		return nil, err
	}
	resolved := proto.CloneOf(source)
	resolved.Password = password
	resolved.ExternalSecret = nil
	return resolved, nil
}

func (d *DBFactory) resolvePassword(ctx context.Context, instance *store.InstanceMessage, source *storepb.DataSource, forGhost bool) (string, error) {
	if source.GetExternalSecret() == nil {
		return source.GetPassword(), nil
	}
	cloud, err := d.licenseService.IsCloudWorkspace(ctx, instance.Workspace)
	if err != nil {
		return "", errors.Join(enterprise.ErrPolicyUnavailable, err)
	}
	if cloud {
		return "", errors.New("external secrets are unavailable in this workspace")
	}
	// On legacy plans gh-ost resolves configured secrets directly, while ordinary
	// drivers fall back to the stored password when the instance lacks access.
	if !forGhost {
		if err := d.licenseService.IsFeatureEnabledForInstance(ctx, instance.Workspace, v1pb.PlanFeature_FEATURE_EXTERNAL_SECRET_MANAGER, instance); err != nil {
			if errors.Is(err, enterprise.ErrPolicyUnavailable) {
				return "", err
			}
			return source.GetPassword(), nil
		}
	}
	return secretlib.ReplaceExternalSecret(ctx, source.GetPassword(), source.GetExternalSecret())
}
