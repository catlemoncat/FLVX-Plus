package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/go-gost/x/registry"
)

// maxRejectedBatchAttempts bounds how often a batch the panel explicitly
// rejected (HTTP 2xx, body other than "ok") is re-sent before it is dropped.
// Transport failures are not counted: those batches are retried indefinitely.
const maxRejectedBatchAttempts = 5

// GlobalTrafficManager 全局流量管理器（所有服务共享）
type GlobalTrafficManager struct {
	mu             sync.RWMutex
	serviceTraffic map[string]*ServiceTraffic // key: 服务名, value: 流量数据
	// pending is the batch currently being delivered. It keeps its ID and its
	// exact contents until the panel has acknowledged it, so a retry after a
	// lost response is the same batch and the panel can count it once.
	pending      *pendingTrafficBatch
	ctx          context.Context
	cancel       context.CancelFunc
	reportTicker *time.Ticker
	stopOnce     sync.Once
}

type pendingTrafficBatch struct {
	id         string
	items      []TrafficReportItem
	attempts   int
	rejections int
}

// ServiceTraffic 单个服务的流量累积
type ServiceTraffic struct {
	mu          sync.Mutex
	ServiceName string
	UpBytes     int64 // 上行流量（累积）
	DownBytes   int64 // 下行流量（累积）
}

var (
	globalManager     *GlobalTrafficManager
	globalManagerOnce sync.Once
)

// GetGlobalTrafficManager 获取全局流量管理器单例
func GetGlobalTrafficManager() *GlobalTrafficManager {
	globalManagerOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		globalManager = &GlobalTrafficManager{
			serviceTraffic: make(map[string]*ServiceTraffic),
			ctx:            ctx,
			cancel:         cancel,
			reportTicker:   time.NewTicker(5 * time.Second),
		}
		// 启动定时上报协程
		go globalManager.startReporting()
	})
	return globalManager
}

// AddTraffic 添加流量到指定服务（由各服务调用）
//
// Bytes are kept keyed by service name even when the service is no longer
// registered: the last interval of a deleted or replaced service must still be
// uploaded once. The entry is dropped after it has been drained.
func (m *GlobalTrafficManager) AddTraffic(serviceName string, upBytes, downBytes int64) {
	if upBytes == 0 && downBytes == 0 {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// 获取或创建服务流量记录
	traffic, exists := m.serviceTraffic[serviceName]
	if !exists {
		traffic = &ServiceTraffic{
			ServiceName: serviceName,
		}
		m.serviceTraffic[serviceName] = traffic
	}

	// 累加流量
	traffic.mu.Lock()
	traffic.UpBytes += upBytes
	traffic.DownBytes += downBytes
	traffic.mu.Unlock()
}

// RemoveServices drops cached traffic counters for services that no longer exist.
func (m *GlobalTrafficManager) RemoveServices(serviceNames ...string) {
	if m == nil || len(serviceNames) == 0 {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for _, name := range serviceNames {
		if m.isTrafficEmptyLocked(name) {
			delete(m.serviceTraffic, name)
		}
	}
}

// RetainServices removes traffic counters for every service not in activeNames.
func (m *GlobalTrafficManager) RetainServices(activeNames map[string]struct{}) {
	if m == nil {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for name := range m.serviceTraffic {
		if _, ok := activeNames[name]; !ok {
			if m.isTrafficEmptyLocked(name) {
				delete(m.serviceTraffic, name)
			}
		}
	}
}

func (m *GlobalTrafficManager) isTrafficEmptyLocked(name string) bool {
	traffic, ok := m.serviceTraffic[name]
	if !ok {
		return true
	}

	traffic.mu.Lock()
	defer traffic.mu.Unlock()
	return traffic.UpBytes == 0 && traffic.DownBytes == 0
}

// startReporting 启动定时上报协程（每5秒执行一次）
func (m *GlobalTrafficManager) startReporting() {

	for {
		select {
		case <-m.reportTicker.C:
			m.collectAndReport()

		case <-m.ctx.Done():
			fmt.Printf("⏹️ 全局流量上报器已停止\n")
			return
		}
	}
}

// collectAndReport 收集所有服务流量并合并上报
//
// Delivery is at-least-once with a stable batch ID: a batch that the panel did
// not acknowledge (network error, lost response) is retried unchanged on the
// next tick, while new traffic keeps accumulating in the per-service counters
// and goes out in the following batch. The panel de-duplicates on (node,
// batch ID), so a batch whose "ok" was lost on the way back is not counted
// twice. A batch the panel explicitly rejects is retried a bounded number of
// times and then dropped, so one poisoned batch cannot block uploads forever.
func (m *GlobalTrafficManager) collectAndReport() {
	m.collectAndReportContext(m.ctx)
}

func (m *GlobalTrafficManager) collectAndReportContext(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	if m.pending == nil {
		if items := m.collectLocked(); len(items) > 0 {
			m.pending = &pendingTrafficBatch{id: newTrafficBatchID(), items: items}
		}
	}
	batch := m.pending
	m.mu.Unlock()

	if batch == nil {
		return
	}

	var totalUp, totalDown int64
	for _, item := range batch.items {
		totalUp += item.U
		totalDown += item.D
	}

	success, err := sendBatchTrafficReportFn(ctx, batch.id, batch.items)
	if err == nil && success {
		m.mu.Lock()
		if m.pending == batch {
			m.pending = nil
		}
		m.mu.Unlock()
		return
	}

	rejected := err == nil || IsPanelRejection(err)

	m.mu.Lock()
	batch.attempts++
	attempts := batch.attempts
	if rejected {
		batch.rejections++
	}
	dropped := rejected && batch.rejections >= maxRejectedBatchAttempts
	if dropped && m.pending == batch {
		m.pending = nil
	}
	m.mu.Unlock()

	switch {
	case dropped:
		fmt.Printf("🗑️ 全局流量上报被面板连续拒绝 %d 次，已丢弃该批次: %v (批次 %s, 总流量: ↑%d ↓%d, %d个服务)\n", batch.rejections, err, batch.id, totalUp, totalDown, len(batch.items))
	case err != nil:
		fmt.Printf("❌ 全局流量上报失败，已保留待下次重试: %v (批次 %s 第 %d 次, 总流量: ↑%d ↓%d, %d个服务)\n", err, batch.id, attempts, totalUp, totalDown, len(batch.items))
	default:
		fmt.Printf("⚠️ 全局流量上报未成功，已保留待下次重试 (批次 %s 第 %d 次, 总流量: ↑%d ↓%d, %d个服务)\n", batch.id, attempts, totalUp, totalDown, len(batch.items))
	}
}

// collectLocked zeroes every non-empty per-service counter and returns its
// contents as report items; entries for services that no longer exist are
// dropped once drained. Caller holds m.mu.
func (m *GlobalTrafficManager) collectLocked() []TrafficReportItem {
	if len(m.serviceTraffic) == 0 {
		return nil
	}
	reportItems := make([]TrafficReportItem, 0, len(m.serviceTraffic))
	for name, traffic := range m.serviceTraffic {
		traffic.mu.Lock()
		up := traffic.UpBytes
		down := traffic.DownBytes
		if up > 0 || down > 0 {
			traffic.UpBytes = 0
			traffic.DownBytes = 0
		}
		traffic.mu.Unlock()

		if up > 0 || down > 0 {
			reportItems = append(reportItems, TrafficReportItem{N: name, U: up, D: down})
		}
		if !registry.ServiceRegistry().IsRegistered(name) {
			delete(m.serviceTraffic, name)
		}
	}
	return reportItems
}

// newTrafficBatchID returns an identifier that is unique per process and
// practically unique across agent restarts: nanosecond time plus 6 random
// bytes. Only [0-9a-z-] so the panel accepts it verbatim.
func newTrafficBatchID() string {
	var rnd [6]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		// crypto/rand failing is extraordinary; the timestamp alone still makes
		// the ID unique within this process.
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + hex.EncodeToString(rnd[:])
}

// sendBatchTrafficReportFn is indirected so tests can simulate upload failures.
var sendBatchTrafficReportFn = sendBatchTrafficReport

// Flush uploads whatever has accumulated (and any pending batch) once,
// synchronously, with its own deadline. It is used at shutdown after the
// services have been closed so the last interval is not lost.
func (m *GlobalTrafficManager) Flush(timeout time.Duration) {
	if m == nil {
		return
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	m.collectAndReportContext(ctx)
}

// Stop 停止全局流量管理器并上报剩余流量
func (m *GlobalTrafficManager) Stop() {
	if m == nil {
		return
	}
	m.stopOnce.Do(func() {
		if m.reportTicker != nil {
			m.reportTicker.Stop()
		}
		if m.cancel != nil {
			m.cancel()
		}
		m.Flush(5 * time.Second)
		fmt.Printf("🛑 全局流量管理器已停止\n")
	})
}

// GetServiceTraffic 获取指定服务的当前流量（用于调试）
func (m *GlobalTrafficManager) GetServiceTraffic(serviceName string) (upBytes, downBytes int64) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if traffic, exists := m.serviceTraffic[serviceName]; exists {
		traffic.mu.Lock()
		upBytes = traffic.UpBytes
		downBytes = traffic.DownBytes
		traffic.mu.Unlock()
	}
	return
}
