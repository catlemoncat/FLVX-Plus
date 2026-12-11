package repo

import (
	"errors"
)

type PlusMonitorSample struct {
	NodeID, CreatedAt int64
	Name              string
	Status            int
	Timestamp         int64
	CPU, Memory, Disk float64
	TCP, UDP          int64
}

// The correlated lookup uses the existing (node_id,timestamp) index and preserves
// nodes without metrics. ID breaks timestamp ties. Works with SQLite/PostgreSQL SQL.
const plusMonitorSnapshotSQL = `SELECT n.id AS node_id, n.created_time AS created_at, n.name, n.status,
 COALESCE(m.timestamp,0) AS timestamp, COALESCE(m.cpu_usage,-1) AS cpu,
 COALESCE(m.mem_usage,-1) AS memory, COALESCE(m.disk_usage,-1) AS disk,
 COALESCE(m.tcp_conns,-1) AS tcp, COALESCE(m.udp_conns,-1) AS udp
 FROM node n LEFT JOIN node_metric m ON m.id = (
 SELECT recent.id FROM node_metric recent WHERE recent.node_id = n.id
 ORDER BY recent.timestamp DESC, recent.id DESC LIMIT 1)
 WHERE n.is_remote = 0 ORDER BY n.id ASC`

func (r *Repository) PlusMonitorSamples() ([]PlusMonitorSample, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	var rows []PlusMonitorSample
	err := r.db.Raw(plusMonitorSnapshotSQL).Scan(&rows).Error
	return rows, err
}
