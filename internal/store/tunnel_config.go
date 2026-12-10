package store

import (
	"context"
	"encoding/json"
	"time"
)

func (s *Store) SetTunnelConfiguration(ctx context.Context, id string, config json.RawMessage, version int64) error {
	result, err := s.db.ExecContext(ctx, `UPDATE services SET tunnel_config=?, tunnel_config_version=?, updated_at=? WHERE id=? AND tunnel_id<>''`, string(config), version, timeText(time.Now()), id)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	return nil
}
