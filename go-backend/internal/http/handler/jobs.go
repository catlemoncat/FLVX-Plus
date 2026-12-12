package handler

import (
	"context"
	"log"
	"runtime/debug"
	"time"
)

var nftablesTrafficCollectInterval = 30 * time.Second

func (h *Handler) StartBackgroundJobs() {
	if h == nil || h.repo == nil {
		return
	}

	h.jobsMu.Lock()
	if h.jobsStarted {
		h.jobsMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.jobsCtx = ctx
	h.jobsCancel = cancel
	h.jobsStarted = true
	h.jobsMu.Unlock()

	// Each job registers itself on the WaitGroup; every run* loop still calls
	// jobsWG.Done() when it returns. Adding/removing a job here no longer has
	// to keep a hard-coded counter in sync.
	for _, job := range []func(context.Context){
		h.runPlusIncidentLoop,
		h.runPlusShadowWeight,
		h.runHourlyStatsLoop,
		h.runDailyMaintenanceLoop,
		h.runNodeRenewalCycleLoop,
		h.runMetricsIngestion,
		h.runHealthChecks,
		h.runTunnelQualityProber,
		h.runValidateLicenseJob,
		h.runNftablesTrafficCollectLoop,
		h.runFederationCleanupRetryLoop,
		func(ctx context.Context) { defer h.jobsWG.Done(); h.dnsMonitor.Run(ctx) },
	} {
		h.jobsWG.Add(1)
		go runJobRecovering(job, ctx)
	}
}

// runJobRecovering runs a background loop and turns a panic into a log line.
// Only HTTP handlers have the recover middleware; without this, one bad metric
// or a nil map in a maintenance job would take the whole panel down. The job's
// own deferred jobsWG.Done still runs because the panic unwinds through it.
func runJobRecovering(job func(context.Context), ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("background job panicked (job stopped, panel keeps running): %v\n%s", r, debug.Stack())
		}
	}()
	job(ctx)
}

// runtimeContext returns the context that bounds event-driven background work
// (reconnect redeploys, retries, nftables SSH calls). It is cancelled by
// StopBackgroundJobs; before jobs start, or in tests that never start them,
// it falls back to context.Background so behaviour is unchanged.
func (h *Handler) runtimeContext() context.Context {
	if h == nil {
		return context.Background()
	}
	h.jobsMu.Lock()
	ctx := h.jobsCtx
	h.jobsMu.Unlock()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// afterFunc is time.AfterFunc bound to the runtime context: when the panel is
// shutting down the callback is dropped instead of firing into a closed
// repository or websocket server.
func (h *Handler) afterFunc(delay time.Duration, fn func()) {
	ctx := h.runtimeContext()
	timer := time.NewTimer(delay)
	go func() {
		select {
		case <-timer.C:
			fn()
		case <-ctx.Done():
			timer.Stop()
		}
	}()
}

// sleepContext sleeps for delay unless the runtime context is cancelled
// first; it reports whether the full delay elapsed.
func (h *Handler) sleepContext(delay time.Duration) bool {
	if delay <= 0 {
		return true
	}
	ctx := h.runtimeContext()
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (h *Handler) runFederationCleanupRetryLoop(ctx context.Context) {
	defer h.jobsWG.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if err := h.retryPendingFederationRuntimeCleanup(); err != nil {
			log.Printf("federation cleanup remains pending: %v", err)
		}
		if err := h.retryPendingTunnelRuntimeCleanup(); err != nil {
			log.Printf("tunnel runtime cleanup remains pending: %v", err)
		}
		h.retryPendingPeerShareOperations()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *Handler) retryPendingPeerShareOperations() {
	nodeIDs, err := h.repo.ListPendingPeerShareNodeIDs()
	if err != nil {
		log.Printf("peer share pending operation lookup failed: %v", err)
		return
	}
	for _, nodeID := range nodeIDs {
		node, err := h.repo.GetNodeByID(nodeID)
		if err != nil || node == nil || node.Status != 1 {
			continue
		}
		if err := h.retryPendingPeerShareResourcesOnNode(nodeID); err != nil {
			log.Printf("peer share resource retry failed node_id=%d err=%v", nodeID, err)
		}
		if err := h.retryPendingPeerShareRoleRuntimesOnNode(nodeID); err != nil {
			log.Printf("peer share role retry failed node_id=%d err=%v", nodeID, err)
		}
	}
}

func (h *Handler) runValidateLicenseJob(ctx context.Context) {
	defer h.jobsWG.Done()
	h.validateLicenseJob()
	ticker := time.NewTicker(12 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.validateLicenseJob()
		}
	}
}

func (h *Handler) validateLicenseJob() {
	if h == nil || h.repo == nil {
		return
	}
	h.licenseValidationMu.Lock()
	defer h.licenseValidationMu.Unlock()

	key, _ := h.repo.GetViteConfigValue("license_key")

	if key == "" {
		return // Nothing to validate
	}

	valResp, err := h.validateLicenseForMachine(key)

	if err != nil {
		// Network and decode failures have no validation response, so retain the
		// current state as a grace period. A rejected machine binding still has
		// the original invalid response and must not stay commercially enabled.
		if licenseValidationErrorIsDefinitive(valResp, err) {
			now := time.Now().UnixMilli()
			_ = h.repo.UpsertConfig("is_commercial", "false", now)
		}
		return
	}

	if !valResp.Meta.Valid {
		// License is invalid (e.g., revoked, suspended, expired). Downgrade the system.
		now := time.Now().UnixMilli()
		_ = h.repo.UpsertConfig("is_commercial", "false", now)
	} else {
		now := time.Now().UnixMilli()
		expiry := valResp.Data.Attributes.Expiry
		if expiry == "" {
			expiry = "never"
		}
		licenseState := map[string]string{
			"is_commercial":  "true",
			"license_expiry": expiry,
		}
		if valResp.MachineID != "" {
			licenseState["license_machine_id"] = valResp.MachineID
		}
		_ = h.repo.UpsertConfigs(licenseState, now)
	}
}

func (h *Handler) StopBackgroundJobs() {
	if h == nil {
		return
	}

	h.jobsMu.Lock()
	if !h.jobsStarted {
		h.jobsMu.Unlock()
		return
	}
	cancel := h.jobsCancel
	h.jobsCancel = nil
	h.jobsCtx = nil
	h.jobsStarted = false
	h.jobsMu.Unlock()

	if cancel != nil {
		cancel()
	}
	h.jobsWG.Wait()
}

func (h *Handler) runMetricsIngestion(ctx context.Context) {
	defer h.jobsWG.Done()
	if h.metrics != nil {
		h.metrics.Start(ctx)
	}
}

func (h *Handler) runHealthChecks(ctx context.Context) {
	defer h.jobsWG.Done()
	if h.healthCheck != nil {
		h.healthCheck.Start(ctx)
	}
}

func (h *Handler) runTunnelQualityProber(ctx context.Context) {
	defer h.jobsWG.Done()
	if h == nil || h.qualityProber == nil {
		return
	}

	h.qualityProber.Start(ctx)
}

func (h *Handler) runNftablesTrafficCollectLoop(ctx context.Context) {
	defer h.jobsWG.Done()
	h.runNftablesStartupReconcile(ctx)
	select {
	case <-ctx.Done():
		return
	default:
		h.runNftablesTrafficCollectJob(time.Now())
	}

	interval := nftablesTrafficCollectInterval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.runNftablesTrafficCollectJob(time.Now())
		}
	}
}

func (h *Handler) runNftablesStartupReconcile(ctx context.Context) {
	if h == nil || h.repo == nil {
		return
	}
	nodes, err := h.repo.ListNftablesNodesForCollection()
	if err != nil {
		log.Printf("nftables startup reconcile failed op=list_nodes err=%v", err)
		return
	}
	for _, node := range nodes {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if err := h.syncNftablesNode(node.NodeID); err != nil {
			log.Printf("nftables startup reconcile failed node_id=%d err=%v", node.NodeID, err)
		}
	}
}

func (h *Handler) runHourlyStatsLoop(ctx context.Context) {
	defer h.jobsWG.Done()

	for {
		wait := durationUntilNextHour(time.Now())
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return
		case <-timer.C:
			h.runStatisticsFlowJob(time.Now())
		}
	}
}

func (h *Handler) runDailyMaintenanceLoop(ctx context.Context) {
	defer h.jobsWG.Done()

	for {
		wait := durationUntilNextDailyMaintenance(time.Now())
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return
		case <-timer.C:
			h.runResetAndExpiryJob(time.Now())
		}
	}
}

func durationUntilNextHour(now time.Time) time.Duration {
	next := now.Truncate(time.Hour).Add(time.Hour)
	return next.Sub(now)
}

func durationUntilNextDailyMaintenance(now time.Time) time.Duration {
	next := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 5, 0, now.Location())
	if !next.After(now) {
		next = next.Add(24 * time.Hour)
	}
	return next.Sub(now)
}

func (h *Handler) runStatisticsFlowJob(now time.Time) {
	if h == nil || h.repo == nil {
		return
	}

	nowMs := now.UnixMilli()
	cutoffMs := nowMs - int64((48*time.Hour)/time.Millisecond)
	if err := h.repo.PurgeOldStatisticsFlows(cutoffMs); err != nil {
		log.Printf("statistics flow job: purge failed: %v", err)
	}

	hourMark := now.Truncate(time.Hour)
	hourText := hourMark.Format("15:04")
	createdTime := hourMark.UnixMilli()

	users, err := h.repo.ListAllUserFlowSnapshots()
	if err != nil {
		log.Printf("statistics flow job: list users failed: %v", err)
		return
	}

	// One query for every user's previous total instead of one per user.
	lastTotals, err := h.repo.GetLastStatisticsFlowTotals()
	if err != nil {
		log.Printf("statistics flow job: load previous totals failed: %v", err)
		lastTotals = nil
	}

	for _, user := range users {
		currentTotal := user.InFlow + user.OutFlow
		increment := currentTotal

		if lastTotal, ok := lastTotals[user.UserID]; ok {
			increment = currentTotal - lastTotal
			if increment < 0 {
				increment = currentTotal
			}
		}

		if err := h.repo.CreateStatisticsFlow(user.UserID, increment, currentTotal, hourText, createdTime); err != nil {
			log.Printf("statistics flow job: record failed user_id=%d: %v", user.UserID, err)
		}
	}
}

func (h *Handler) runResetAndExpiryJob(now time.Time) {
	if h == nil || h.repo == nil {
		return
	}

	h.resetMonthlyFlow(now)
	h.resetUserQuotaWindows(now)
	h.disableExpiredUsers(now.UnixMilli())
	h.disableExpiredUserTunnels(now.UnixMilli())
}

func (h *Handler) resetMonthlyFlow(now time.Time) {
	currentDay := now.Day()
	lastDay := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, now.Location()).Day()

	// These run once a day; a silent failure means a user's monthly counter
	// never resets or an expired account stays enabled with nothing in the log.
	if err := h.repo.ResetUserMonthlyFlow(currentDay, lastDay); err != nil {
		log.Printf("monthly reset: user flow reset failed: %v", err)
	}
	if err := h.repo.ResetUserTunnelMonthlyFlow(currentDay, lastDay); err != nil {
		log.Printf("monthly reset: user tunnel flow reset failed: %v", err)
	}
}

func (h *Handler) disableExpiredUsers(nowMs int64) {
	userIDs, err := h.repo.ListExpiredActiveUserIDs(nowMs)
	if err != nil {
		log.Printf("expiry job: list expired users failed: %v", err)
		return
	}

	for _, userID := range userIDs {
		forwards, err := h.listActiveForwardsByUser(userID)
		if err != nil {
			log.Printf("expiry job: list forwards failed user_id=%d: %v", userID, err)
		} else {
			h.pauseForwardRecords(forwards, nowMs)
		}
		if err := h.repo.DisableUser(userID); err != nil {
			log.Printf("expiry job: disable user failed user_id=%d: %v", userID, err)
		}
	}
}

func (h *Handler) disableExpiredUserTunnels(nowMs int64) {
	items, err := h.repo.ListExpiredActiveUserTunnels(nowMs)
	if err != nil {
		log.Printf("expiry job: list expired user tunnels failed: %v", err)
		return
	}

	for _, item := range items {
		forwards, err := h.listActiveForwardsByUserTunnel(item.UserID, item.TunnelID)
		if err != nil {
			log.Printf("expiry job: list forwards failed user_id=%d tunnel_id=%d: %v", item.UserID, item.TunnelID, err)
		} else {
			h.pauseForwardRecords(forwards, nowMs)
		}
		if err := h.repo.DisableUserTunnel(item.ID); err != nil {
			log.Printf("expiry job: disable user tunnel failed id=%d: %v", item.ID, err)
		}
	}
}

func (h *Handler) runNodeRenewalCycleLoop(ctx context.Context) {
	defer h.jobsWG.Done()

	for {
		wait := durationUntilNextNodeRenewalCycle(time.Now())
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return
		case <-timer.C:
			h.runNodeRenewalCycleJob(time.Now())
		}
	}
}

func durationUntilNextNodeRenewalCycle(now time.Time) time.Duration {
	next := now.Truncate(6 * time.Hour).Add(6 * time.Hour)
	return next.Sub(now)
}

func (h *Handler) runNodeRenewalCycleJob(now time.Time) {
	if h == nil || h.repo == nil {
		return
	}

	advanced, err := h.repo.AdvanceNodeRenewalCycles(now.UnixMilli())
	if err != nil {
		return
	}

	_ = advanced
}
