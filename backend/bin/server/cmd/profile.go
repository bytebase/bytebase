package cmd

import (
	"os"
	"time"

	"github.com/google/uuid"

	"github.com/bytebase/bytebase/backend/component/config"
)

func getBaseProfile(dataDir string) *config.Profile {
	config := &config.Profile{
		ExternalURL:                flags.externalURL,
		Port:                       flags.port,     // Using flags.port as our gRPC server port.
		DatastorePort:              flags.port + 2, // Using flags.port + 2 as our datastore port.
		HA:                         flags.ha,
		SaaS:                       flags.saas,
		SQLReviewV2:                flags.saas,
		MetricsRemoteAccess:        flags.metricsRemoteAccess,
		Debug:                      flags.debug,
		DataDir:                    dataDir,
		Version:                    version,
		GitCommit:                  gitcommit,
		PgURL:                      os.Getenv("PG_URL"),
		SampleProjectInstancePgURL: os.Getenv("SAMPLE_PROJECT_INSTANCE_PG_URL"),
		ReplicaID:                  uuid.NewString(),
		StripeAPISecret:            os.Getenv("STRIPE_API_SECRET"),
		StripeWebhookSecret:        os.Getenv("STRIPE_WEBHOOK_SECRET"),
		CloudSeatPurchasesPaused:   os.Getenv("CLOUD_SEAT_PURCHASES_PAUSED") == "true",
		LicensePrivateKey:          os.Getenv("LICENSE_PRIVATE_KEY"),
	}

	config.LastActiveTS.Store(time.Now().Unix())
	config.RuntimeMemoryProfileThreshold.Store(flags.memoryProfileThreshold)
	return config
}

func resolveProfile() (*config.Profile, error) {
	if err := checkDataDir(); err != nil {
		return nil, err
	}
	return activeProfile(flags.dataDir), nil
}

func isDocker() bool {
	if _, err := os.Stat("/etc/bb.env"); err == nil {
		return true
	}
	return false
}
