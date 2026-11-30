package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/hbh27867/zmf-creation-center/client/internal/appdir"
	"github.com/hbh27867/zmf-creation-center/client/internal/desktop"
	"github.com/hbh27867/zmf-creation-center/client/internal/jobs"
	"github.com/hbh27867/zmf-creation-center/client/internal/netutil"
	"github.com/hbh27867/zmf-creation-center/client/internal/resources"
	"github.com/hbh27867/zmf-creation-center/client/internal/server"
	"github.com/hbh27867/zmf-creation-center/client/internal/settings"
	"github.com/hbh27867/zmf-creation-center/client/internal/store"
	"github.com/hbh27867/zmf-creation-center/client/internal/updater"
	"github.com/hbh27867/zmf-creation-center/client/web"
)

// Version is overridden at release build time via -ldflags "-X main.Version=v...".
var Version = "1.0.0-dev"

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "version" {
		fmt.Println("ZMF 创作中心", Version)
		return
	}

	netutil.InstallDefaultTransport()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	srv, closeBackend, err := bootBackend(ctx)
	if err != nil {
		log.Fatalf("ZMF 创作中心初始化失败：%v", err)
	}
	defer closeBackend()

	mode := "gui"
	autoStart := false
	rest := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == desktop.AutoStartArg {
			autoStart = true
			continue
		}
		if len(rest) == 0 && mode == "gui" {
			switch {
			case arg == "web":
				mode = "web"
				continue
			case arg == "gui":
				mode = "gui"
				continue
			}
		}
		rest = append(rest, arg)
	}

	if mode == "web" {
		fs := flag.NewFlagSet("web", flag.ExitOnError)
		port := fs.Int("port", server.DefaultPort, "监听端口")
		noOpen := fs.Bool("no-open", false, "不自动打开浏览器")
		_ = fs.Parse(rest)

		srv.Host = desktop.WebHost()
		addr, err := srv.Listen(ctx, *port)
		if err != nil {
			log.Fatalf("启动服务失败：%v", err)
		}
		fmt.Printf("ZMF 创作中心 Web 模式已就绪：%s\n按 Ctrl+C 停止。\n", addr)
		if !*noOpen {
			_ = desktop.OpenBrowser(addr + "/")
		}
		<-ctx.Done()
		return
	}

	st := settings.Get()
	if st.HasPrivacyConsent() {
		go func(enabled bool) {
			if err := desktop.SetAutoStart(enabled); err != nil {
				log.Printf("同步开机自启设置失败：%v", err)
			}
		}(st.LaunchAtLogin)
	}

	addr, err := srv.Listen(ctx, server.DefaultPort)
	if err != nil {
		log.Fatalf("启动本地服务失败：%v", err)
	}
	go func() {
		_, _ = srv.EnsureClipperExtension()
	}()
	showMain := !autoStart || !st.MinimizeToTray
	if err := desktop.Run(Version, srv, addr, showMain); err != nil {
		log.Fatalf("桌面界面异常：%v", err)
	}
}

func bootBackend(ctx context.Context) (*server.Server, func(), error) {
	db, err := store.Open(appdir.DBPath())
	if err != nil {
		return nil, nil, err
	}

	userPackDir := appdir.Resources()
	bundledDir := findBundledPack(userPackDir)
	if bundledDir != "" {
		_ = updater.InstallBundled(bundledDir, userPackDir)
	}
	if resources.HasBuiltinMarker(userPackDir) {
		if err := resources.EnsureBuiltin(userPackDir); err != nil {
			log.Printf("升级内置参考资源包失败：%v", err)
		}
	}
	locateCandidates := []string{
		os.Getenv("ZMF_PACK_DIR"),
		userPackDir,
		bundledDir,
	}
	locateCandidates = append(locateCandidates, findDevSkillCheckouts()...)
	if packDir, err := resources.Locate(locateCandidates...); err == nil {
		if pack, lErr := resources.Load(packDir); lErr == nil {
			resources.SetCurrent(pack)
		} else {
			log.Printf("加载本地资源包 %s 失败：%v", packDir, lErr)
		}
	}
	if resources.Current() == nil {
		if err := resources.EnsureBuiltin(userPackDir); err != nil {
			log.Printf("释放内置参考资源包失败：%v", err)
		} else if pack, lErr := resources.Load(userPackDir); lErr == nil {
			resources.SetCurrent(pack)
		} else {
			log.Printf("加载内置参考资源包失败：%v", lErr)
		}
	}

	srv := newServer(db, userPackDir, bundledDir)

	jm := jobs.New(db, nil, func(ev jobs.Event) {
		srv.Emit("job", ev)
		if ev.Type == "run" {
			srv.Emit("run", ev)
		}
	})
	jm.PluginProviders = srv.CommunityProviders
	srv.Jobs = jm
	jm.Start(ctx, jobs.DefaultWorkers)

	return srv, func() {
		srv.CloseV2()
		if srv.DSH != nil {
			srv.DSH.Stop()
		}
		_ = db.Close()
	}, nil
}

func newServer(db *store.DB, packDir, bundledDir string) *server.Server {
	srv := server.New(Version)
	srv.DB = db
	srv.Web = web.FS
	srv.PackDir = packDir
	srv.Bundled = bundledDir
	srv.RegisterBuiltins()
	return srv
}

func findBundledPack(userPackDir string) string {
	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "resources"),
			filepath.Join(exeDir, "..", "Resources", "resources"),
		)
	}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(cwd, "resources"),
			filepath.Join(cwd, "..", "handraw-style", "dist", "client-resources"),
		)
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".handraw-style", "client-resources"))
	}
	// When Windows data dir moved off C: (#125), seed from any previously downloaded
	// %APPDATA%\zmf-client\resources pack so styles/layouts/colors/tones appear immediately.
	if appdata := strings.TrimSpace(os.Getenv("APPDATA")); appdata != "" {
		legacyRes := filepath.Join(appdata, appdir.AppName, "resources")
		if !strings.EqualFold(filepath.Clean(legacyRes), filepath.Clean(userPackDir)) {
			candidates = append(candidates, legacyRes)
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(filepath.Join(c, "references", "styles.json")); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func findDevSkillCheckouts() []string {
	var out []string
	if cwd, err := os.Getwd(); err == nil {
		out = append(out, filepath.Join(cwd, "..", "handraw-style"))
	}
	if exe, err := os.Executable(); err == nil {
		out = append(out, filepath.Join(filepath.Dir(exe), "..", "handraw-style"))
	}
	return out
}
