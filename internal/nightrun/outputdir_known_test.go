package nightrun

// 验收补漏：T-P8-33。独立验收指出 Scheduler.OutputDir 的 known 布尔没有独立
// 断言（任务二的两条测试断言的是 HTTP 层的 output_dir）。这里直接钉住三态：
// 客户端不支持 → unknown；支持且成功 → known + 路径；支持但失败 → unknown。

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

// outputDirComfy 在既有 fakeComfy 上加一个 OutputDirectory，实现可选接口。
type outputDirComfy struct {
	*fakeComfy
	dir string
	err error
}

func (c outputDirComfy) OutputDirectory(context.Context) (string, error) {
	if c.err != nil {
		return "", c.err
	}
	return c.dir, nil
}

func TestSchedulerOutputDirKnownFlag(t *testing.T) {
	root := t.TempDir()
	store, err := OpenRunStore(filepath.Join(root, "run.sqlite"), nil)
	if err != nil {
		t.Fatalf("打开夜跑状态库失败: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	run := func(name string, client ComfyClient) *Scheduler {
		t.Helper()
		scheduler, err := NewScheduler(SchedulerConfig{
			Store:     store,
			Client:    client,
			OutputDir: filepath.Join(root, "out"),
		})
		if err != nil {
			t.Fatalf("构造调度器失败: %v", err)
		}
		// 计划里没有任务：只跑解析产物目录这一段。
		if _, err := scheduler.Run(context.Background(), name); err != nil {
			t.Fatalf("运行 %s 失败: %v", name, err)
		}
		return scheduler
	}

	// 1) 客户端不实现可选接口 → unknown，且路径为空。
	plain := run("plan-plain", &fakeComfy{})
	if directory, known := plain.OutputDir(); known || directory != "" {
		t.Fatalf("不支持时必须 unknown，实际 known=%v dir=%q", known, directory)
	}

	// 2) 实现且成功 → known + 报告的路径。
	resolved := run("plan-resolved", outputDirComfy{fakeComfy: &fakeComfy{}, dir: "C:/ComfyUI/output"})
	directory, known := resolved.OutputDir()
	if !known || directory != "C:/ComfyUI/output" {
		t.Fatalf("解析成功必须 known，实际 known=%v dir=%q", known, directory)
	}

	// 3) 实现但失败 → unknown，路径不得被猜成任何值。
	failed := run("plan-failed", outputDirComfy{fakeComfy: &fakeComfy{}, err: errors.New("boom")})
	if directory, known := failed.OutputDir(); known || directory != "" {
		t.Fatalf("解析失败必须 unknown，实际 known=%v dir=%q", known, directory)
	}
}
