package cleaner

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/enterprise"
	"github.com/bytebase/bytebase/backend/store"
)

const (
	cleanupInterval             = 1 * time.Hour
	staleDetectionInterval      = 30 * time.Second
	stalenessThreshold          = 1 * time.Minute
	planCheckRunTimeout         = 10 * time.Minute
	heartbeatRetentionPeriod    = 1 * time.Hour
	oauth2ClientRetentionPeriod = 30 * 24 * time.Hour // 30 days of inactivity
	// LoginAttemptRetentionPeriod must exceed every lockout window, or the
	// purge would delete still-running locks. Exported so the auth service's
	// TestLoginAttemptRetentionOutlivesLockouts can assert the coupling; the
	// longest window today is ten minutes, so rows idle for an hour are dead.
	LoginAttemptRetentionPeriod = 1 * time.Hour
)

// DataCleaner periodically cleans up expired data from the database.
type DataCleaner struct {
	store          *store.Store
	licenseService *enterprise.LicenseService
}

// NewDataCleaner creates a new DataCleaner.
func NewDataCleaner(store *store.Store, licenseService *enterprise.LicenseService) *DataCleaner {
	return &DataCleaner{
		store:          store,
		licenseService: licenseService,
	}
}

// Run starts the DataCleaner.
func (c *DataCleaner) Run(ctx context.Context, wg *sync.WaitGroup) {
	defer wg.Done()

	// The first cleanup of a long history can take minutes, which must not hold
	// up stale run detection.
	var taskRunLogWG sync.WaitGroup
	defer taskRunLogWG.Wait()
	taskRunLogWG.Go(func() { c.runTaskRunLogCleanup(ctx) })

	cleanupTicker := time.NewTicker(cleanupInterval)
	defer cleanupTicker.Stop()

	staleTicker := time.NewTicker(staleDetectionInterval)
	defer staleTicker.Stop()

	slog.Debug("Data cleaner started",
		slog.Duration("cleanupInterval", cleanupInterval),
		slog.Duration("staleDetectionInterval", staleDetectionInterval))

	// Run cleanup immediately on startup
	c.cleanup(ctx)
	c.detectStaleTaskRuns(ctx)
	c.detectStalePlanCheckRuns(ctx)
	c.detectStaleReviewRuns(ctx)

	for {
		select {
		case <-cleanupTicker.C:
			if err := c.licenseService.CheckReplicaLimit(ctx); err != nil {
				slog.Warn("Data cleaner skipped due to HA license restriction", log.BBError(err))
				continue
			}
			c.cleanup(ctx)
		case <-staleTicker.C:
			if err := c.licenseService.CheckReplicaLimit(ctx); err != nil {
				slog.Warn("Stale detection skipped due to HA license restriction", log.BBError(err))
				continue
			}
			c.detectStaleTaskRuns(ctx)
			c.detectStalePlanCheckRuns(ctx)
			c.detectStaleReviewRuns(ctx)
		case <-ctx.Done():
			return
		}
	}
}

func (c *DataCleaner) cleanup(ctx context.Context) {
	c.cleanupOAuth2Data(ctx)
	c.cleanupWebRefreshTokens(ctx)
	c.cleanupEmailVerificationCodes(ctx)
	c.cleanupLoginAttempts(ctx)
	c.cleanupStaleHeartbeats(ctx)
	c.cleanupExpiredVCSProviderUsers(ctx)
}

func (c *DataCleaner) detectStaleTaskRuns(ctx context.Context) {
	rowsAffected, err := c.store.FailStaleTaskRuns(ctx, stalenessThreshold)
	if err != nil {
		slog.Error("Failed to detect stale task runs", log.BBError(err))
		return
	}
	if rowsAffected > 0 {
		slog.Info("Marked stale task runs as failed", slog.Int64("count", rowsAffected))
	}
}

func (c *DataCleaner) detectStaleReviewRuns(ctx context.Context) {
	rowsAffected, err := c.store.FailStaleReviewRuns(ctx, stalenessThreshold)
	if err != nil {
		slog.Error("Failed to detect stale review runs", log.BBError(err))
		return
	}
	if rowsAffected > 0 {
		slog.Info("Marked stale review runs as failed", slog.Int64("count", rowsAffected))
	}
}

func (c *DataCleaner) detectStalePlanCheckRuns(ctx context.Context) {
	rowsAffected, err := c.store.FailStalePlanCheckRuns(ctx, planCheckRunTimeout)
	if err != nil {
		slog.Error("Failed to detect stale plan check runs", log.BBError(err))
		return
	}
	if rowsAffected > 0 {
		slog.Info("Marked stale plan check runs as failed", slog.Int64("count", rowsAffected))
	}
}

func (c *DataCleaner) cleanupStaleHeartbeats(ctx context.Context) {
	rowsAffected, err := c.store.DeleteStaleReplicaHeartbeats(ctx, heartbeatRetentionPeriod)
	if err != nil {
		slog.Error("Failed to clean up stale replica heartbeats", log.BBError(err))
		return
	}
	if rowsAffected > 0 {
		slog.Info("Cleaned up stale replica heartbeats", slog.Int64("count", rowsAffected))
	}
}

func (c *DataCleaner) cleanupExpiredVCSProviderUsers(ctx context.Context) {
	rowsAffected, err := c.store.DeleteExpiredVCSProviderUsers(ctx, store.VCSProviderUserActiveWindow)
	if err != nil {
		slog.Error("Failed to clean up expired VCS provider users", log.BBError(err))
		return
	}
	if rowsAffected > 0 {
		slog.Info("Cleaned up expired VCS provider users", slog.Int64("count", rowsAffected))
	}
}

func (c *DataCleaner) cleanupOAuth2Data(ctx context.Context) {
	// Clean up expired authorization codes
	if rowsAffected, err := c.store.DeleteExpiredOAuth2AuthorizationCodes(ctx); err != nil {
		slog.Error("Failed to clean up expired OAuth2 authorization codes", log.BBError(err))
	} else if rowsAffected > 0 {
		slog.Info("Cleaned up expired OAuth2 authorization codes", slog.Int64("count", rowsAffected))
	}

	// Clean up expired refresh tokens
	if rowsAffected, err := c.store.DeleteExpiredOAuth2RefreshTokens(ctx); err != nil {
		slog.Error("Failed to clean up expired OAuth2 refresh tokens", log.BBError(err))
	} else if rowsAffected > 0 {
		slog.Info("Cleaned up expired OAuth2 refresh tokens", slog.Int64("count", rowsAffected))
	}

	// Clean up inactive OAuth2 clients (DCR clients that haven't been used)
	expireBefore := time.Now().Add(-oauth2ClientRetentionPeriod)
	if rowsAffected, err := c.store.DeleteExpiredOAuth2Clients(ctx, expireBefore); err != nil {
		slog.Error("Failed to clean up inactive OAuth2 clients", log.BBError(err))
	} else if rowsAffected > 0 {
		slog.Info("Cleaned up inactive OAuth2 clients", slog.Int64("count", rowsAffected))
	}
}

func (c *DataCleaner) cleanupWebRefreshTokens(ctx context.Context) {
	if rowsAffected, err := c.store.DeleteExpiredWebRefreshTokens(ctx); err != nil {
		slog.Error("Failed to clean up expired web refresh tokens", log.BBError(err))
	} else if rowsAffected > 0 {
		slog.Info("Cleaned up expired web refresh tokens", slog.Int64("count", rowsAffected))
	}
}

func (c *DataCleaner) cleanupLoginAttempts(ctx context.Context) {
	if rowsAffected, err := c.store.DeleteStaleLoginAttempts(ctx, LoginAttemptRetentionPeriod); err != nil {
		slog.Error("Failed to clean up stale login attempts", log.BBError(err))
	} else if rowsAffected > 0 {
		slog.Info("Cleaned up stale login attempts", slog.Int64("count", rowsAffected))
	}
}

func (c *DataCleaner) cleanupEmailVerificationCodes(ctx context.Context) {
	if rowsAffected, err := c.store.DeleteExpiredEmailVerificationCodes(ctx); err != nil {
		slog.Error("Failed to clean up expired email verification codes", log.BBError(err))
	} else if rowsAffected > 0 {
		slog.Info("Cleaned up expired email verification codes", slog.Int64("count", rowsAffected))
	}
}

func (c *DataCleaner) runTaskRunLogCleanup(ctx context.Context) {
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()
	c.cleanupTaskRunLogs(ctx)
	for {
		select {
		case <-ticker.C:
			if err := c.licenseService.CheckReplicaLimit(ctx); err != nil {
				slog.Warn("Task run log cleanup skipped due to HA license restriction", log.BBError(err))
				continue
			}
			c.cleanupTaskRunLogs(ctx)
		case <-ctx.Done():
			return
		}
	}
}

func (c *DataCleaner) cleanupTaskRunLogs(ctx context.Context) {
	taskRuns, err := c.store.ListTaskRunsWithExpiredCommandLog(ctx)
	if err != nil {
		slog.Error("Failed to list task runs with expired logs", log.BBError(err))
		return
	}
	var count int
	for _, taskRun := range taskRuns {
		acquired, err := c.store.PurgeTaskRunCommandLog(ctx, taskRun.ProjectID, taskRun.UID)
		if err != nil {
			slog.Error("Failed to clean up task run log",
				slog.String("project", taskRun.ProjectID), slog.Int64("taskRun", taskRun.UID), log.BBError(err))
			break
		}
		if !acquired {
			// Another replica is cleaning up the same list.
			break
		}
		count++
	}
	if count > 0 {
		slog.Info("Cleaned up expired task run logs", slog.Int("count", count))
	}
}
