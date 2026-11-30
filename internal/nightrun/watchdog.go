package nightrun

import (
	"context"
	"fmt"
	"time"
)

// HeartbeatOnce reads durable state and writes the complete 60-second metric
// snapshot. It is safe to call from a separate watchdog process.
func (s *Service) HeartbeatOnce(ctx context.Context, planID string) (Heartbeat, error) {
	plan, err := s.getPlan(ctx, planID)
	if err != nil {
		return Heartbeat{}, err
	}
	heartbeat := Heartbeat{
		PlanID: plan.ID, Status: plan.Status, StartedAt: plan.StartedAt,
		LastHeartbeatAt: s.cfg.Now().UTC(),
	}
	activeSlots := map[string]bool{}
	for _, item := range plan.Items {
		switch item.State {
		case Planned:
			heartbeat.PlannedCount++
		case Compiled:
			heartbeat.CompiledCount++
		case Submitting:
			heartbeat.SubmittingCount++
		case Submitted:
			heartbeat.SubmittedCount++
		case Running:
			heartbeat.RunningCount++
		case Succeeded:
			heartbeat.SucceededCount++
		case Failed:
			heartbeat.FailedCount++
		case Unknown:
			heartbeat.UnknownCount++
		default:
			heartbeat.Diagnostic = "unknown item state: " + string(item.State)
		}
		if !item.State.Terminal() && item.State != Unknown {
			activeSlots[item.SeriesID+"\x00"+item.SlotID] = true
		}
	}
	heartbeat.ActiveSlotCount = len(activeSlots)
	heartbeat.QueueDepth = heartbeat.SubmittedCount + heartbeat.RunningCount
	if reader, ok := s.executor.(QueueDepthReader); ok {
		if depth, depthErr := reader.QueueDepth(ctx); depthErr == nil && depth > heartbeat.QueueDepth {
			heartbeat.QueueDepth = depth
		}
	}
	heartbeat.DiskFreeBytes, _ = diskFreeBytes(outputDirectory(plan, s.cfg.OutputDir))
	if !s.cfg.DisableDiskCheck && heartbeat.DiskFreeBytes < s.cfg.MinDiskFree {
		heartbeat.Diagnostic = "disk below 5 GB"
	}
	heartbeat.ComfyUIHealthy = true
	if health := s.healthChecker(); health != nil {
		healthy, healthErr := health.Healthy(ctx, plan)
		heartbeat.ComfyUIHealthy = healthErr == nil && healthy
		if !heartbeat.ComfyUIHealthy {
			if err := s.pauseAfterHealthFailure(ctx, planID); err == nil {
				heartbeat.ComfyUIHealthy = true
			} else if heartbeat.Diagnostic == "" {
				heartbeat.Diagnostic = "local service unhealthy"
			}
		}
	}
	if plan.StartedAt != nil {
		elapsedMinutes := time.Since(*plan.StartedAt).Minutes()
		if elapsedMinutes > 0 && heartbeat.SucceededCount > 0 {
			rate := float64(heartbeat.SucceededCount) / elapsedMinutes
			remaining := len(plan.Items) - heartbeat.SucceededCount
			heartbeat.EstimatedRemainingMinutes = float64(remaining) / rate
		}
	}
	if !plan.LastProgressAt.IsZero() && s.cfg.Now().Sub(plan.LastProgressAt) >= s.cfg.StaleAfter {
		heartbeat.Stale = true
		heartbeat.Diagnostic = "no progress for 15 minutes"
	}
	if heartbeat.Stale || (!heartbeat.ComfyUIHealthy && s.healthChecker() != nil) || (!s.cfg.DisableDiskCheck && heartbeat.DiskFreeBytes < s.cfg.MinDiskFree) {
		code := "WATCHDOG_STALE"
		message := heartbeat.Diagnostic
		if !heartbeat.ComfyUIHealthy {
			code = "SERVICE_UNHEALTHY"
		} else if !s.cfg.DisableDiskCheck && heartbeat.DiskFreeBytes < s.cfg.MinDiskFree {
			code = "DISK_LOW"
		}
		if err := s.pause(ctx, planID, code, message); err != nil {
			latest, latestErr := s.getPlan(ctx, planID)
			if latestErr != nil || latest.Status != PlanPaused {
				return Heartbeat{}, err
			}
		}
		if latest, err := s.getPlan(ctx, planID); err == nil {
			heartbeat.Status = latest.Status
		}
	}
	if err := retryBusyError(ctx, s.cfg, func() error { return s.repo.SaveHeartbeat(ctx, heartbeat) }); err != nil {
		return Heartbeat{}, err
	}
	s.logEvent(Event{
		Timestamp: heartbeat.LastHeartbeatAt, PlanID: planID, Stage: "watchdog",
		Status: string(heartbeat.Status), ErrorCode: map[bool]string{true: "STALE", false: ""}[heartbeat.Stale],
		Message: safeMessage(heartbeat.Diagnostic), DurationMS: 0,
	})
	return heartbeat, nil
}

func (s *Service) watch(ctx context.Context, planID string) {
	for {
		heartbeat, err := s.HeartbeatOnce(ctx, planID)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.emit(Event{Timestamp: s.cfg.Now().UTC(), PlanID: planID, Stage: "watchdog", Status: "failed", ErrorCode: errorCode(err), Message: safeMessage(err.Error())})
			_ = s.pause(ctx, planID, errorCode(err), "watchdog 持久化失败，暂停派发")
			return
		}
		if heartbeat.Status == PlanCompleted || heartbeat.Status == PlanFailed {
			return
		}
		if heartbeat.Status == PlanPaused {
			return
		}
		timer := time.NewTimer(s.cfg.WatchdogInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (s *Service) MetricsSummary(heartbeat Heartbeat) string {
	return fmt.Sprintf("success=%d failed=%d unknown=%d queue=%d stale=%t", heartbeat.SucceededCount, heartbeat.FailedCount, heartbeat.UnknownCount, heartbeat.QueueDepth, heartbeat.Stale)
}
