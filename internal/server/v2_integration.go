package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"

	"github.com/hbh27867/zmf-creation-center/client/internal/appdir"
	"github.com/hbh27867/zmf-creation-center/client/internal/h3"
	"github.com/hbh27867/zmf-creation-center/client/internal/nightrun"
	"github.com/hbh27867/zmf-creation-center/client/internal/settings"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmf/comfy"
	"github.com/hbh27867/zmf-creation-center/client/internal/zmfseries"
)

func (s *Server) registerV2(m *http.ServeMux) {
	if s.DB == nil {
		return
	}
	// 抽卡 29 条路由只依赖 SQLite，不依赖夜跑服务。放在夜跑初始化之前，
	// 这样夜跑初始化失败（failV2）也不会把它们一起带成 404。
	s.registerGacha(m)

	s.seriesAPI = NewSeriesAPI(store.NewSeriesRepository(s.DB))
	s.seriesAPI.Register(m)
	s.h3API = NewH3API(store.NewH3Repository(s.DB), h3.NewMockClient()).WithReviewGate(s.seriesAPI.Service()).WithConfirmGate()
	s.h3API.Register(m)

	baseURL := s.addr
	if baseURL == "" {
		baseURL = "http://127.0.0.1:1"
	}
	executor, err := nightrun.NewLocalExecutor(nightrun.LocalExecutorConfig{BaseURL: baseURL, Token: s.Token})
	if err != nil {
		s.failV2(err)
		return
	}
	health, err := nightrun.NewLocalWorkflowHealth(nightrun.LocalExecutorConfig{BaseURL: baseURL, Token: s.Token})
	if err != nil {
		s.failV2(err)
		return
	}
	writer, err := nightrun.NewJSONLEventWriter(filepath.Join(appdir.Logs(), "nightrun-events.jsonl"))
	if err != nil {
		s.failV2(err)
		return
	}
	s.nightRunLog = writer
	outputDir := settings.Get().WorksDir
	if outputDir == "" {
		outputDir = appdir.DefaultWorks()
	}
	nightRepo, err := store.NewNightRunRepository(s.DB)
	if err != nil {
		s.failV2(err)
		return
	}
	service, err := nightrun.New(nightRepo, executor, nightrun.Config{
		Context:     s.v2Context,
		OutputDir:   outputDir,
		ReportDir:   filepath.Join(appdir.Root(), "nightrun", "reports"),
		EventWriter: writer.LogEvent,
		OnLogError: func(err error) {
			if s.Log != nil {
				s.Log.Error("夜跑事件日志写入失败", "error", err)
			}
		},
		Health:      health,
		QueueSource: nightRepo,
	})
	if err != nil {
		s.failV2(err)
		return
	}
	s.nightRun = service
	s.nightRun.Controller().SetComfyUIURL(comfy.DefaultBaseURL)
	s.nightRunAPI = NewNightRunAPI(service)
	s.nightRunAPI.H3, s.nightRunAPI.Repo = s.h3API, nightRepo
	s.nightRunAPI.Register(m)
	NewZMFAttributionAPI(s.DB).Register(m)
	compare := NewZMFCompareAPI(s.DB, store.NewSeriesRepository(s.DB), nil, "")
	compare.Resolve = s.resolveZMFCompareContext
	compare.Register(m)
}

func (s *Server) resolveZMFCompareContext() (*catalog.Hub, string, error) {
	reject := func(err error) (*catalog.Hub, string, error) {
		return nil, "", zmfseries.CompareReject(http.StatusUnprocessableEntity, "catalog_unavailable", "spec", err.Error())
	}
	workflowStore, err := s.currentWorkflowStore()
	if err != nil {
		return reject(err)
	}
	if _, err := workflowStore.Load(); err != nil {
		return reject(err)
	}
	profileRaw, err := json.Marshal(workflowStore.Profile)
	if err != nil {
		return reject(err)
	}
	modelHash, err := catalog.ModelProfileHash(profileRaw)
	if err != nil {
		return reject(err)
	}
	hub, err := s.zmfHub(zmfCompileRequest{})
	if err != nil {
		if apiErr, ok := err.(*apiError); ok {
			return reject(errors.New(apiErr.Msg))
		}
		return reject(err)
	}
	return hub, modelHash, nil
}

// ActiveLocalTasks counts work that would lose its ledger write-back if the
// process exited: legacy generation jobs plus night-run and H3 queue entries.
func (s *Server) ActiveLocalTasks(ctx context.Context) int {
	count := 0
	if s.Jobs != nil {
		count += s.Jobs.Active()
	}
	if s.nightRun != nil {
		if snapshot, err := s.nightRun.Queue(ctx); err == nil {
			count += snapshot.ActiveCount
		}
	}
	return count
}

func (s *Server) failV2(err error) {
	s.v2Err = fmt.Errorf("initialize ZMF v2 night run: %w", err)
	s.CloseV2()
	if s.Log != nil {
		s.Log.Error("ZMF v2 夜跑初始化失败", "error", err)
	}
}

func (s *Server) startV2(ctx context.Context) error {
	if s.v2Err != nil {
		return s.v2Err
	}
	if s.nightRun == nil {
		return nil
	}
	if s.h3API != nil {
		if _, err := s.h3API.Service.RecoverSubmitting(); err != nil {
			return fmt.Errorf("recover ZMF H3 submissions: %w", err)
		}
		if err := s.nightRunAPI.ResumeH3Queue(ctx); err != nil {
			return fmt.Errorf("query ZMF H3 queue: %w", err)
		}
	}
	if err := s.nightRun.Recover(ctx); err != nil {
		return fmt.Errorf("recover ZMF night run: %w", err)
	}
	return nil
}

func (s *Server) resumeV2(ctx context.Context) {
	if s.nightRun == nil || ctx.Err() != nil {
		return
	}
	if err := s.nightRun.Resume(ctx); err != nil && s.Log != nil {
		s.Log.Error("ZMF 夜跑恢复失败", "error", err)
	}
}

func (s *Server) CloseV2() {
	s.v2CloseOnce.Do(func() {
		s.gachaDeps.close()
		if s.nightRun != nil {
			s.nightRun.Close()
		}
		if s.nightRunLog != nil {
			if err := s.nightRunLog.Close(); err != nil && s.Log != nil {
				s.Log.Error("关闭夜跑事件日志失败", "error", err)
			}
		}
	})
}
