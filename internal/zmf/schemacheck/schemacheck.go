// Package schemacheck answers one question before a real run: is this machine's
// 抽卡 database complete?
//
// P8 任务六（阻断项 B2）。这里不做集中式迁移框架，也不把五个库合并成一个 ——
// 那会动到 P0–P7 的全部包。做法只有两层：按固定顺序调用各包已有的 Open 函数
// （它们内部建表是幂等的），再用 sqlite_master 逐库核对表名。
//
// 表清单来自第 0 步的 grep 实测，加上本阶段新增的 cloud_config，没有抄任何历史
// 文档里的表名或数字。
package schemacheck

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/hbh27867/zmf-creation-center/client/internal/config"
	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/director"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/gene"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/pool"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/review"
)

// Expected is the table list of every 抽卡 database file.
var Expected = map[string][]string{
	"gacha.sqlite": {
		"zmf_gene_cards",
		"zmf_gene_meta",
		"zmf_candidate_cache",
		"zmf_gene_extract_queue",
		"zmf_pool_cards",
		"zmf_pool_weights",
	},
	"run.sqlite": {
		"zmf_run_tasks",
		"zmf_run_events",
	},
	"preflight.sqlite": {
		"zmf_model_manifest",
		"zmf_preflight_log",
	},
	"review.sqlite": {
		"zmf_review_events",
		"zmf_review_sessions",
	},
	"director.sqlite": {
		"zmf_director_plans",
		"zmf_director_jobs",
		"cloud_config",
	},
}

// dbOrder fixes the order of both the check and the create pass.
var dbOrder = []string{
	"gacha.sqlite",
	"run.sqlite",
	"preflight.sqlite",
	"review.sqlite",
	"director.sqlite",
}

// DBReport is one database file: what was expected, what is there, what is
// missing and what is extra.
type DBReport struct {
	DBFile   string   `json:"db_file"`
	Exists   bool     `json:"exists"`
	Expected []string `json:"expected"`
	Found    []string `json:"found"`
	Missing  []string `json:"missing"`
	Extra    []string `json:"extra"`
}

// Report is the whole machine: one DBReport per file plus the aggregates.
type Report struct {
	Root          string     `json:"root"`
	OK            bool       `json:"ok"`
	TotalExpected int        `json:"total_expected"`
	TotalFound    int        `json:"total_found"`
	Missing       []string   `json:"missing"`
	Extra         []string   `json:"extra"`
	Databases     []DBReport `json:"databases"`
}

// tableNames reads the user tables of one SQLite file. A file that does not
// exist yet reports no tables and is never created as a side effect.
func tableNames(path string) ([]string, bool, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("schemacheck: 读取库文件失败: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, true, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return nil, true, fmt.Errorf("schemacheck: 读取表清单失败: %w", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, true, err
		}
		if strings.HasPrefix(name, "sqlite_") {
			continue
		}
		names = append(names, name)
	}
	return names, true, rows.Err()
}

// Verify reads every database and compares it with Expected. It writes nothing.
func Verify(root string) (Report, error) {
	report := Report{Root: root, OK: true, Missing: []string{}, Extra: []string{}}
	for _, name := range dbOrder {
		expected := append([]string{}, Expected[name]...)
		sort.Strings(expected)
		entry := DBReport{DBFile: name, Expected: expected, Missing: []string{}, Extra: []string{}}
		found, exists, err := tableNames(filepath.Join(root, name))
		if err != nil {
			return Report{}, err
		}
		entry.Exists = exists
		sort.Strings(found)
		entry.Found = found
		present := make(map[string]struct{}, len(found))
		for _, table := range found {
			present[table] = struct{}{}
		}
		wanted := make(map[string]struct{}, len(expected))
		for _, table := range expected {
			wanted[table] = struct{}{}
			if _, ok := present[table]; !ok {
				entry.Missing = append(entry.Missing, table)
				report.Missing = append(report.Missing, name+":"+table)
			}
		}
		for _, table := range found {
			if _, ok := wanted[table]; !ok {
				entry.Extra = append(entry.Extra, table)
				report.Extra = append(report.Extra, name+":"+table)
			}
		}
		report.TotalExpected += len(expected)
		report.TotalFound += len(found)
		report.Databases = append(report.Databases, entry)
	}
	report.OK = len(report.Missing) == 0
	return report, nil
}

// missingError renders the missing tables as one line.
func missingError(report Report) error {
	return fmt.Errorf("schemacheck: 库缺表：%s", strings.Join(report.Missing, ", "))
}

// EnsureAll creates every table by calling each package's own Open once, then
// verifies. A database file that already exists but is missing a table is
// reported instead of being silently repaired: a damaged library must be seen.
func EnsureAll(root string) error {
	if strings.TrimSpace(root) == "" {
		return fmt.Errorf("schemacheck: 数据目录为空")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("schemacheck: 创建数据目录失败: %w", err)
	}
	before, err := Verify(root)
	if err != nil {
		return err
	}
	var damaged []string
	for _, db := range before.Databases {
		if !db.Exists || len(db.Missing) == 0 {
			continue
		}
		for _, table := range db.Missing {
			damaged = append(damaged, db.DBFile+":"+table)
		}
	}
	if len(damaged) > 0 {
		return fmt.Errorf("schemacheck: 库缺表：%s", strings.Join(damaged, ", "))
	}
	if err := openAll(root); err != nil {
		return err
	}
	after, err := Verify(root)
	if err != nil {
		return err
	}
	if len(after.Missing) > 0 {
		return missingError(after)
	}
	return nil
}

// openAll calls the existing Open functions once each, in a fixed order. Every
// handle is closed again before returning.
func openAll(root string) error {
	gachaPath := filepath.Join(root, "gacha.sqlite")
	geneStore, err := gene.Open(gachaPath)
	if err != nil {
		return fmt.Errorf("schemacheck: 打开基因库失败: %w", err)
	}
	defer geneStore.Close()
	poolStore, err := pool.Open(gachaPath)
	if err != nil {
		return fmt.Errorf("schemacheck: 打开卡池失败: %w", err)
	}
	defer poolStore.Close()
	if _, err := gene.NewExtractQueue(geneStore, stubSpecSource{}, stubLiked{}); err != nil {
		return fmt.Errorf("schemacheck: 建提取队列表失败: %w", err)
	}

	runStore, err := nightrun.OpenRunStore(filepath.Join(root, "run.sqlite"), nil)
	if err != nil {
		return fmt.Errorf("schemacheck: 打开夜跑状态库失败: %w", err)
	}
	defer runStore.Close()

	manifestStore, err := nightrun.OpenManifestStore(filepath.Join(root, "preflight.sqlite"), nil)
	if err != nil {
		return fmt.Errorf("schemacheck: 打开预检库失败: %w", err)
	}
	defer manifestStore.Close()

	reviewer, err := review.Open(review.Config{
		DBPath:  filepath.Join(root, "review.sqlite"),
		Cards:   stubCards{},
		Extract: stubExtract{},
	})
	if err != nil {
		return fmt.Errorf("schemacheck: 打开审图库失败: %w", err)
	}
	defer reviewer.Close()

	directorPath := filepath.Join(root, "director.sqlite")
	service, err := director.NewService(director.ServiceConfig{
		DBPath:  directorPath,
		DataDir: root,
		Cards:   stubCardLookup{},
		ClientProvider: func() (*director.Client, error) {
			return nil, director.ErrCloudConfigMissing
		},
	})
	if err != nil {
		return fmt.Errorf("schemacheck: 打开导演库失败: %w", err)
	}
	defer service.Close()

	configStore, err := config.Open(directorPath)
	if err != nil {
		return fmt.Errorf("schemacheck: 打开云端配置库失败: %w", err)
	}
	defer configStore.Close()
	return nil
}

// ---- 建表用的最小端口桩：只建表，不读不写任何业务数据 --------------------

type stubSpecSource struct{}

func (stubSpecSource) LoadSpecSource(string) (gene.SpecSourceData, error) {
	return gene.SpecSourceData{}, fmt.Errorf("schemacheck: 不读出图单")
}

type stubLiked struct{}

func (stubLiked) IsLiked(string) (bool, error) { return false, nil }

type stubCards struct{}

func (stubCards) State(string) (review.CardState, error) { return review.CardState{}, nil }
func (stubCards) ActiveCount() (int, error)               { return 0, nil }
func (stubCards) Remove(string) error                     { return nil }
func (stubCards) Hide(string) error                       { return nil }

type stubExtract struct{}

func (stubExtract) Enqueue(string) error                       { return nil }
func (stubExtract) RunBatch() (review.ExtractResult, error)    { return review.ExtractResult{}, nil }

type stubCardLookup struct{}

func (stubCardLookup) ActiveCard(string) (director.CardBrief, error) {
	return director.CardBrief{}, director.ErrCardNotFound
}

func (stubCardLookup) ActiveCards() ([]director.CardBrief, error) { return nil, nil }
