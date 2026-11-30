package zmfseries

import (
	"context"
	"sort"
	"strings"
)

var platformAliases = map[string]string{
	"douyin": "douyin", "抖音": "douyin",
	"xiaohongshu": "xiaohongshu", "xhs": "xiaohongshu", "小红书": "xiaohongshu",
	"bilibili": "bilibili", "b站": "bilibili", "哔哩哔哩": "bilibili",
	"wechat_channels": "wechat_channels", "wechat": "wechat_channels", "视频号": "wechat_channels",
}

func NormalizePlatform(value string) (string, error) {
	platform, ok := platformAliases[strings.ToLower(strings.TrimSpace(value))]
	if !ok {
		return "", invalid("", "platform", "平台必须是抖音、小红书、B站或视频号")
	}
	return platform, nil
}

func normalizePublish(input Publish) (Publish, error) {
	var err error
	if input.Platform, err = NormalizePlatform(input.Platform); err != nil {
		return Publish{}, err
	}
	if input.PublishedAt.IsZero() {
		return Publish{}, invalid("", "published_at", "发布时间不能为空")
	}
	if input.VideoPath, err = cleanRequired(input.VideoPath, "video_path", "视频路径", 1000); err != nil {
		return Publish{}, err
	}
	if input.Views < 0 || input.Likes < 0 || input.DMs < 0 || input.Sales < 0 {
		return Publish{}, invalid("", "metrics", "浏览量、点赞、私信和成交不能为负数")
	}
	if input.CompletionRate < 0 || input.CompletionRate > 100 {
		return Publish{}, invalid("", "completion_rate", "完播率必须在 0–100 之间")
	}
	return input, nil
}

func (s *Service) CreatePublish(ctx context.Context, input Publish) (*Publish, error) {
	publish, err := normalizePublish(input)
	if err != nil {
		return nil, err
	}
	if _, err := s.repo.GetSeries(ctx, publish.SeriesID); err != nil {
		return nil, repositoryError(err)
	}
	now := s.now().UTC()
	publish.ID = newID("publish")
	publish.CreatedAt, publish.UpdatedAt = now, now
	if err := s.repo.CreatePublish(ctx, &publish); err != nil {
		return nil, repositoryError(err)
	}
	return &publish, nil
}

func (s *Service) ListPublish(ctx context.Context, seriesID string) ([]Publish, error) {
	if seriesID != "" {
		if _, err := s.repo.GetSeries(ctx, seriesID); err != nil {
			return nil, repositoryError(err)
		}
	}
	items, err := s.repo.ListPublish(ctx, seriesID)
	if err != nil {
		return nil, repositoryError(err)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].PublishedAt.Equal(items[j].PublishedAt) {
			return items[i].ID < items[j].ID
		}
		return items[i].PublishedAt.After(items[j].PublishedAt)
	})
	return items, nil
}

func (s *Service) GetPublish(ctx context.Context, id string) (*Publish, error) {
	publish, err := s.repo.GetPublish(ctx, id)
	if err != nil {
		return nil, repositoryError(err)
	}
	return publish, nil
}

func (s *Service) UpdatePublish(ctx context.Context, id string, input Publish) (*Publish, error) {
	current, err := s.repo.GetPublish(ctx, id)
	if err != nil {
		return nil, repositoryError(err)
	}
	if input.SeriesID == "" {
		input.SeriesID = current.SeriesID
	}
	if input.SeriesID != current.SeriesID {
		return nil, invalid("", "series_id", "发布记录的系列不能更改")
	}
	publish, err := normalizePublish(input)
	if err != nil {
		return nil, err
	}
	if _, err := s.repo.GetSeries(ctx, publish.SeriesID); err != nil {
		return nil, repositoryError(err)
	}
	publish.ID = id
	publish.CreatedAt = current.CreatedAt
	publish.UpdatedAt = s.now().UTC()
	if err := s.repo.UpdatePublish(ctx, &publish); err != nil {
		return nil, repositoryError(err)
	}
	return &publish, nil
}

func (s *Service) DeletePublish(ctx context.Context, id string) error {
	if _, err := s.repo.GetPublish(ctx, id); err != nil {
		return repositoryError(err)
	}
	if err := s.repo.DeletePublish(ctx, id); err != nil {
		return repositoryError(err)
	}
	return nil
}

func aggregatePublish(items []Publish) PublishTotals {
	total := PublishTotals{Records: len(items)}
	var completion float64
	for _, item := range items {
		total.Views += item.Views
		total.Likes += item.Likes
		total.DMs += item.DMs
		total.Sales += item.Sales
		completion += item.CompletionRate
	}
	if total.Records > 0 {
		total.CompletionRate = completion / float64(total.Records)
	}
	return total
}

// SeriesSummary combines assembly, review, portrait readiness and publish data.
func (s *Service) SeriesSummary(ctx context.Context, seriesID string) (*SeriesSummary, error) {
	series, slots, err := s.GetSeries(ctx, seriesID)
	if err != nil {
		return nil, err
	}
	variants, err := s.repo.ListVariants(ctx, seriesID)
	if err != nil {
		return nil, repositoryError(err)
	}
	publishes, err := s.repo.ListPublish(ctx, seriesID)
	if err != nil {
		return nil, repositoryError(err)
	}
	portraitReady := map[string]bool{}
	portraitExists := map[string]bool{}
	for _, variant := range variants {
		if variant.Orientation != OrientationPortrait {
			continue
		}
		portraitExists[variant.SlotID] = true
		if variant.GeneratedImageID != "" && variant.Verdict == "pass" {
			portraitReady[variant.SlotID] = true
		}
	}
	summary := &SeriesSummary{Series: *series, TotalSlots: len(slots), Publish: aggregatePublish(publishes)}
	motionChecked, motionPass := 0, 0
	for _, slot := range slots {
		candidates, err := s.repo.ListCandidates(ctx, slot.ID)
		if err != nil {
			return nil, repositoryError(err)
		}
		stats, err := calculateStats(candidates)
		if err != nil {
			return nil, err
		}
		summary.PendingReview += stats.PendingReview
		summary.SelectedImages += stats.SelectedCount
		motionChecked += stats.MotionChecked
		motionPass += stats.MotionChecked - stats.MotionFailures
		if stats.SelectedCount > 0 {
			summary.FilledSlots++
			if !portraitExists[slot.ID] {
				summary.PendingPortrait++
			}
		}
		if slot.PrimaryImageID != "" && portraitReady[slot.ID] {
			summary.ReadyForMotion++
		}
	}
	if summary.TotalSlots > 0 {
		summary.FillRate = float64(summary.FilledSlots) / float64(summary.TotalSlots)
	}
	summary.MotionPassRate = rate(motionPass, motionChecked)
	return summary, nil
}

// Today returns domain-owned dashboard data. Night-run/H3 live state remains an
// integrator merge so this package does not depend on those agents' packages.
func (s *Service) Today(ctx context.Context) (*TodaySummary, error) {
	now := s.now()
	series, err := s.ListSeries(ctx)
	if err != nil {
		return nil, err
	}
	publishes, err := s.repo.ListPublish(ctx, "")
	if err != nil {
		return nil, repositoryError(err)
	}
	date := now.Format("2006-01-02")
	summary := &TodaySummary{Date: date, Publish: aggregatePublish(publishes), Series: []SeriesSummary{}}
	for _, world := range series {
		if world.Status != SeriesStatusActive {
			continue
		}
		item, err := s.SeriesSummary(ctx, world.ID)
		if err != nil {
			return nil, err
		}
		summary.ActiveSeries++
		summary.TotalSlots += item.TotalSlots
		summary.FilledSlots += item.FilledSlots
		summary.PendingReview += item.PendingReview
		summary.PendingPortrait += item.PendingPortrait
		summary.ReadyForMotion += item.ReadyForMotion
		for _, publish := range publishes {
			if publish.SeriesID == world.ID && publish.PublishedAt.In(now.Location()).Format("2006-01-02") == date {
				summary.TodayPublications++
			}
		}
		summary.Series = append(summary.Series, *item)
	}
	summary.PendingCohorts = map[string]int{"main": 0, "probe": 0, "portrait": 0}
	for _, cohort := range []string{"main", "probe", "portrait"} {
		queue, err := s.ReviewQueue(ctx, "", cohort)
		if err != nil {
			return nil, err
		}
		summary.PendingCohorts[cohort] = queue.Pending
	}
	summary.PendingReview = summary.PendingCohorts["main"]
	summary.PendingProbe = summary.PendingCohorts["probe"]
	summary.PendingPortrait = summary.PendingCohorts["portrait"]
	if summary.TotalSlots > 0 {
		summary.FillRate = float64(summary.FilledSlots) / float64(summary.TotalSlots)
	}
	return summary, nil
}
