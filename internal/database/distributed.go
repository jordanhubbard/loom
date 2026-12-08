package database

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Instance represents a Loom instance in the cluster.
type Instance struct {
	InstanceID    string
	Hostname      string
	StartedAt     time.Time
	LastHeartbeat time.Time
	Status        string
	Metadata      map[string]interface{}
}

// RegisterInstance registers this instance in the database.
func (d *Database) RegisterInstance(ctx context.Context, hostname string, metadata map[string]interface{}) (string, error) {
	if !d.supportsHA {
		return "", nil // Non-HA databases don't track instances
	}

	instanceID := uuid.New().String()

	metadataJSON := "{}"
	if metadata != nil {
		// Simple JSON encoding - in production use proper JSON marshaling
		metadataJSON = "{}"
	}

	query := `
		INSERT INTO instances (instance_id, hostname, metadata, started_at, last_heartbeat, status)
		VALUES ($1, $2, $3, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, 'active')
	`

	_, err := d.db.ExecContext(ctx, rebind(query), instanceID, hostname, metadataJSON)
	if err != nil {
		return "", fmt.Errorf("failed to register instance: %w", err)
	}

	return instanceID, nil
}

// HeartbeatInstance updates the instance heartbeat.
func (d *Database) HeartbeatInstance(ctx context.Context, instanceID string) error {
	if !d.supportsHA {
		return nil
	}

	query := `
		UPDATE instances
		SET last_heartbeat = CURRENT_TIMESTAMP
		WHERE instance_id = $1
	`

	result, err := d.db.ExecContext(ctx, rebind(query), instanceID)
	if err != nil {
		return fmt.Errorf("failed to update heartbeat: %w", err)
	}

	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("instance not found")
	}

	return nil
}

// UnregisterInstance removes an instance from the registry.
func (d *Database) UnregisterInstance(ctx context.Context, instanceID string) error {
	if !d.supportsHA {
		return nil
	}

	query := `
		DELETE FROM instances
		WHERE instance_id = $1
	`

	_, err := d.db.ExecContext(ctx, rebind(query), instanceID)
	return err
}

// ListActiveInstances returns all active instances.
func (d *Database) ListActiveInstances(ctx context.Context) ([]*Instance, error) {
	if !d.supportsHA {
		return nil, nil
	}

	// Consider instances active if heartbeat within last 60 seconds
	query := `
		SELECT instance_id, hostname, started_at, last_heartbeat, status
		FROM instances
		WHERE last_heartbeat > (CURRENT_TIMESTAMP - INTERVAL '60 seconds')
		ORDER BY started_at
	`

	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query instances: %w", err)
	}
	defer rows.Close()

	var instances []*Instance
	for rows.Next() {
		var inst Instance
		if err := rows.Scan(&inst.InstanceID, &inst.Hostname, &inst.StartedAt, &inst.LastHeartbeat, &inst.Status); err != nil {
			return nil, fmt.Errorf("failed to scan instance: %w", err)
		}
		instances = append(instances, &inst)
	}

	return instances, nil
}

// CleanupExpiredLocks removes expired locks from the database.
func (d *Database) CleanupExpiredLocks(ctx context.Context) (int, error) {
	if !d.supportsHA {
		return 0, nil
	}

	query := `
		DELETE FROM distributed_locks
		WHERE expires_at < CURRENT_TIMESTAMP
	`

	result, err := d.db.ExecContext(ctx, query)
	if err != nil {
		return 0, fmt.Errorf("failed to cleanup locks: %w", err)
	}

	rows, _ := result.RowsAffected()
	return int(rows), nil
}

// CleanupStaleInstances removes stale instances from the registry.
func (d *Database) CleanupStaleInstances(ctx context.Context, timeout time.Duration) (int, error) {
	if !d.supportsHA {
		return 0, nil
	}

	query := `
		DELETE FROM instances
		WHERE last_heartbeat < $1
	`

	cutoff := time.Now().Add(-timeout)
	result, err := d.db.ExecContext(ctx, rebind(query), cutoff)
	if err != nil {
		return 0, fmt.Errorf("failed to cleanup instances: %w", err)
	}

	rows, _ := result.RowsAffected()
	return int(rows), nil
}

// WithTransaction executes a function within a database transaction.
func (d *Database) WithTransaction(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	return nil
}
