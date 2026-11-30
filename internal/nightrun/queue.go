package nightrun

import (
	"context"
	"sort"
	"time"
)

// QueueSource reads H3 rows from the same local ledger. Listing is read-only.
type QueueSource interface {
	H3QueueTasks(ctx context.Context) ([]QueueTask, error)
}

type QueueTask struct {
	ID              string    `json:"id"`
	Kind            string    `json:"kind"` // nightrun | h3
	PlanID          string    `json:"plan_id,omitempty"`
	SeriesID        string    `json:"series_id"`
	SlotID          string    `json:"slot_id"`
	TaskID          string    `json:"task_id,omitempty"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	ElapsedSeconds  int64     `json:"elapsed_seconds"`
	OutputPath      string    `json:"output_path,omitempty"`
	OutputPaths     []string  `json:"output_paths,omitempty"`
	ErrorCode       string    `json:"error_code,omitempty"`
	Message         string    `json:"message,omitempty"`
	DurationSeconds int       `json:"duration_seconds,omitempty"`
	Resolution      string    `json:"resolution,omitempty"`
	CostUSD         float64   `json:"cost_usd,omitempty"`
}

type QueueSnapshot struct {
	ActiveCount int         `json:"active_count"`
	Tasks       []QueueTask `json:"tasks"`
}

func QueueTaskActive(status string) bool {
	switch status {
	case "planned", "compiled", "submitting", "submitted", "running", "unknown", "stop_requested":
		return true
	default:
		return false
	}
}

func (s *Service) Queue(ctx context.Context) (QueueSnapshot, error) {
	now := s.cfg.Now().UTC()
	plans, err := s.repo.ListPlans(ctx)
	if err != nil {
		return QueueSnapshot{}, err
	}
	snapshot := QueueSnapshot{Tasks: []QueueTask{}}
	for _, plan := range plans {
		for _, item := range plan.Items {
			outputs := []string{}
			if reader, ok := s.repo.(interface {
				ItemOutputPaths(context.Context, string) ([]string, error)
			}); ok {
				outputs, _ = reader.ItemOutputPaths(ctx, item.ID)
			}
			task := QueueTask{ID: item.ID, Kind: "nightrun", PlanID: plan.ID, SeriesID: item.SeriesID, SlotID: item.SlotID,
				TaskID: item.TaskID, Status: string(item.State), CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
				ErrorCode: item.ErrorCode, Message: item.Message, OutputPaths: outputs}
			snapshot.Tasks = append(snapshot.Tasks, task)
		}
	}
	if source := s.cfg.QueueSource; source != nil {
		h3Tasks, err := source.H3QueueTasks(ctx)
		if err != nil {
			return QueueSnapshot{}, err
		}
		snapshot.Tasks = append(snapshot.Tasks, h3Tasks...)
	}
	for i := range snapshot.Tasks {
		task := &snapshot.Tasks[i]
		end := task.UpdatedAt
		if QueueTaskActive(task.Status) || end.IsZero() || end.Before(task.CreatedAt) {
			end = now
		}
		if !task.CreatedAt.IsZero() {
			task.ElapsedSeconds = int64(end.Sub(task.CreatedAt).Seconds())
			if task.ElapsedSeconds < 0 {
				task.ElapsedSeconds = 0
			}
		}
		if len(task.OutputPaths) > 0 && task.OutputPath == "" {
			task.OutputPath = task.OutputPaths[0]
		}
		if QueueTaskActive(task.Status) {
			snapshot.ActiveCount++
		}
	}
	sort.Slice(snapshot.Tasks, func(i, j int) bool {
		if snapshot.Tasks[i].CreatedAt.Equal(snapshot.Tasks[j].CreatedAt) {
			return snapshot.Tasks[i].ID < snapshot.Tasks[j].ID
		}
		return snapshot.Tasks[i].CreatedAt.After(snapshot.Tasks[j].CreatedAt)
	})
	return snapshot, nil
}

// RefreshQueueTask is query/reconciliation only. It cannot call Submit, even for
// submitted/running/accepted work after a restart.
func (s *Service) RefreshQueueTask(ctx context.Context, kind, id string) (QueueTask, error) {
	if kind == "nightrun" {
		item, err := s.getItem(ctx, id)
		if err != nil {
			return QueueTask{}, err
		}
		if item.State == Unknown {
			item, err = s.Reconcile(ctx, id)
		} else {
			switch item.State {
			case Submitted, Running:
				err = s.poll(ctx, item)
			case Planned, Compiled, Submitting:
				err = Invalid("QUERY_NOT_ALLOWED", "尚未取得 task_id，不能查询或重提")
			}
		}
		if err != nil {
			return QueueTask{}, err
		}
		item, err = s.getItem(ctx, id)
		if err != nil {
			return QueueTask{}, err
		}
		return QueueTask{ID: item.ID, Kind: kind, PlanID: item.PlanID, SeriesID: item.SeriesID, SlotID: item.SlotID, TaskID: item.TaskID,
			Status: string(item.State), CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt, ErrorCode: item.ErrorCode, Message: item.Message}, nil
	}
	return QueueTask{}, Invalid("UNKNOWN_QUEUE_KIND", "未知队列类型")
}
