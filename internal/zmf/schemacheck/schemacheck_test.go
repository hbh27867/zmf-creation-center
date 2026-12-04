package schemacheck

// P8 任务六的自检：T-P8-17 / T-P8-18 / T-P8-19。
// 全部在 t.TempDir() 里建库，不读用户真实数据目录。

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func expectedTotal() int {
	total := 0
	for _, tables := range Expected {
		total += len(tables)
	}
	return total
}

// T-P8-17：空临时目录 → EnsureAll 后 Verify 的 Missing 为空，Found 总数等于清单总数。
func TestEnsureAllCreatesEveryTable(t *testing.T) {
	root := t.TempDir()
	if err := EnsureAll(root); err != nil {
		t.Fatalf("EnsureAll 失败: %v", err)
	}
	report, err := Verify(root)
	if err != nil {
		t.Fatalf("Verify 失败: %v", err)
	}
	if len(report.Missing) != 0 {
		t.Fatalf("建表后仍有缺表: %v", report.Missing)
	}
	if report.TotalExpected != expectedTotal() {
		t.Fatalf("清单总数 = %d, 期望 %d", report.TotalExpected, expectedTotal())
	}
	if report.TotalFound != report.TotalExpected {
		t.Fatalf("Found 总数 = %d, 期望等于清单总数 %d", report.TotalFound, report.TotalExpected)
	}
	if !report.OK {
		t.Fatalf("建表后 report.OK 应为 true")
	}
}

// T-P8-18：连续执行两次 → 第二次无错误，表数不变。
func TestEnsureAllIdempotent(t *testing.T) {
	root := t.TempDir()
	if err := EnsureAll(root); err != nil {
		t.Fatalf("第一次 EnsureAll 失败: %v", err)
	}
	first, err := Verify(root)
	if err != nil {
		t.Fatalf("第一次 Verify 失败: %v", err)
	}
	if err := EnsureAll(root); err != nil {
		t.Fatalf("第二次 EnsureAll 失败: %v", err)
	}
	second, err := Verify(root)
	if err != nil {
		t.Fatalf("第二次 Verify 失败: %v", err)
	}
	if second.TotalFound != first.TotalFound {
		t.Fatalf("第二次表数 = %d, 期望与第一次相同 %d", second.TotalFound, first.TotalFound)
	}
	if len(second.Extra) != 0 {
		t.Fatalf("第二次不应多出表: %v", second.Extra)
	}
}

// T-P8-35（验收补漏）：missingError 必须把每一条缺表都写进错误信息。
func TestMissingErrorListsTables(t *testing.T) {
	err := missingError(Report{Missing: []string{"run.sqlite:zmf_run_events", "gacha.sqlite:zmf_pool_cards"}})
	if err == nil {
		t.Fatalf("有缺表时必须返回错误")
	}
	for _, want := range []string{"run.sqlite:zmf_run_events", "gacha.sqlite:zmf_pool_cards"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("错误信息缺 %s: %v", want, err)
		}
	}
}

// T-P8-19：建好后手工 DROP TABLE 一张 → Verify 的 Missing 恰好包含这张表名，
// EnsureAll 返回的错误信息里出现该表名。
func TestVerifyDetectsMissingTable(t *testing.T) {
	root := t.TempDir()
	if err := EnsureAll(root); err != nil {
		t.Fatalf("EnsureAll 失败: %v", err)
	}

	db, err := sql.Open("sqlite", filepath.Join(root, "run.sqlite"))
	if err != nil {
		t.Fatalf("打开 run.sqlite 失败: %v", err)
	}
	if _, err := db.Exec(`DROP TABLE zmf_run_events`); err != nil {
		db.Close()
		t.Fatalf("DROP TABLE 失败: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("关闭库失败: %v", err)
	}

	report, err := Verify(root)
	if err != nil {
		t.Fatalf("Verify 失败: %v", err)
	}
	if len(report.Missing) != 1 {
		t.Fatalf("Missing = %v, 期望恰好一条", report.Missing)
	}
	if !strings.Contains(report.Missing[0], "zmf_run_events") {
		t.Fatalf("Missing 条目应指向被删的表: %q", report.Missing[0])
	}

	ensureErr := EnsureAll(root)
	if ensureErr == nil {
		t.Fatalf("缺表时 EnsureAll 必须报错，不能悄悄补齐")
	}
	if !strings.Contains(ensureErr.Error(), "zmf_run_events") {
		t.Fatalf("EnsureAll 错误信息应含表名: %v", ensureErr)
	}
}
