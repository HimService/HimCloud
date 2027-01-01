package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/mycloud/mycloud/internal/shared/config"
)

const (
	// EnvOverlaySupervised 標記行程已由外層 Overlay 監督器拉起，避免遞迴啟動。
	EnvOverlaySupervised = "MYCLOUD_OVERLAY_SUPERVISED"
	// EnvEntrypointSupervised 由 Docker/Pterodactyl entrypoint.sh 設定，避免雙層監督。
	EnvEntrypointSupervised = "MYCLOUD_ENTRYPOINT_SUPERVISED"
	// overlayFastCrashWindow 若熱更新版本啟動後短於此時間即非正常崩潰，自動回退至基底版本防變磚。
	overlayFastCrashWindow = 10 * time.Second
)

// OverlayTarget 描述一個已驗證可執行的熱更新 Overlay 目標。
type OverlayTarget struct {
	Tag        string
	BinaryPath string
	WebDistDir string
}

// ResolveUpdateRoot 與 updater.Service 採用一致規則解析熱更新根目錄。
func ResolveUpdateRoot(cfg *config.Config) string {
	if envRoot := strings.TrimSpace(os.Getenv("UPDATE_ROOT")); envRoot != "" {
		return envRoot
	}
	if info, err := os.Stat("/home/container"); err == nil && info.IsDir() {
		return "/home/container/updates"
	}
	if cfg != nil && strings.TrimSpace(cfg.App.DataDir) != "" {
		return filepath.Join(cfg.App.DataDir, "updates")
	}
	return filepath.Join("data", "updates")
}

// ResolveActiveOverlay 檢查 updateRoot/current.txt 所指向的熱更新版本是否完整可用。
func ResolveActiveOverlay(updateRoot, targetOS string) (*OverlayTarget, bool) {
	if strings.TrimSpace(updateRoot) == "" {
		return nil, false
	}
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	raw, err := os.ReadFile(filepath.Join(updateRoot, "current.txt"))
	if err != nil {
		return nil, false
	}
	tag := strings.TrimSpace(string(raw))
	if tag == "" || strings.Contains(tag, "..") || strings.ContainsAny(tag, `/\`) {
		return nil, false
	}
	binName := "mycloud"
	if targetOS == "windows" {
		binName = "mycloud.exe"
	}
	releaseDir := filepath.Join(updateRoot, "releases", tag)
	binPath := filepath.Join(releaseDir, binName)
	webDist := filepath.Join(releaseDir, "web", "dist")
	webIndex := filepath.Join(webDist, "index.html")

	binInfo, bErr := os.Stat(binPath)
	if bErr != nil || binInfo.IsDir() || binInfo.Size() == 0 {
		return nil, false
	}
	webInfo, wErr := os.Stat(webIndex)
	if wErr != nil || webInfo.IsDir() || webInfo.Size() == 0 {
		return nil, false
	}

	absBin, err := filepath.Abs(binPath)
	if err == nil {
		binPath = absBin
	}
	absWeb, err := filepath.Abs(webDist)
	if err == nil {
		webDist = absWeb
	}
	return &OverlayTarget{
		Tag:        tag,
		BinaryPath: binPath,
		WebDistDir: webDist,
	}, true
}

// ClearActiveOverlay 清除 current.txt 與 current 符號連結（用於防變磚自動回退）。
func ClearActiveOverlay(updateRoot string) {
	if strings.TrimSpace(updateRoot) == "" {
		return
	}
	_ = os.Remove(filepath.Join(updateRoot, "current"))
	_ = os.Remove(filepath.Join(updateRoot, "current.txt"))
}

// RunWithOverlaySupervisor 在獨立主機（Windows / Linux systemd）上提供與 Docker entrypoint.sh
// 等價的熱更新切換、無縫重啟（ExitCode 75）與 10 秒快崩自動回退保護。
// 若已由 entrypoint.sh 或外層監督器啟動，則直接執行 runBase。
func RunWithOverlaySupervisor(cfg *config.Config, args []string, runBase func(*config.Config) error) error {
	// 已處於外層監督器（Docker/Pterodactyl entrypoint.sh 或父行程）時直接執行本體
	if os.Getenv(EnvEntrypointSupervised) == "1" || os.Getenv(EnvOverlaySupervised) == "1" {
		return runBase(cfg)
	}

	updateRoot := ResolveUpdateRoot(cfg)
	selfExe, _ := os.Executable()
	selfAbs, _ := filepath.Abs(selfExe)

	for {
		// 1. 若已有已啟用的 Overlay 版本且與目前執行檔不同，啟動 Overlay 子行程並監督生命週期
		if target, ok := ResolveActiveOverlay(updateRoot, runtime.GOOS); ok && !sameFilePath(selfAbs, target.BinaryPath) {
			startAt := time.Now()
			exitCode, err := runOverlayChild(target.BinaryPath, target.WebDistDir, args)
			if err == nil && exitCode == 0 {
				return nil
			}
			if exitCode == ExitCodeRestart {
				// 收到後台更新／回滾重啟訊號，1 秒後重新讀取 current.txt 切換至最新目標
				time.Sleep(time.Second)
				continue
			}
			// 防變磚保護：熱更新版本啟動後 10 秒內異常崩潰，自動清除指標並回退至基底版本
			if time.Since(startAt) < overlayFastCrashWindow {
				fmt.Fprintf(os.Stderr, "[MyCloud] 警告：熱更新版本 %s 啟動後於 %s 內異常結束（exit=%d），自動回退至原始版本！\n",
					target.Tag, time.Since(startAt).Round(time.Millisecond), exitCode)
				ClearActiveOverlay(updateRoot)
				time.Sleep(time.Second)
				continue
			}
			if err != nil {
				return err
			}
			return fmt.Errorf("熱更新版本 %s 異常結束 (exit=%d)", target.Tag, exitCode)
		}

		// 2. 執行基底版本；若基底版本在執行中完成後台一鍵更新並回傳 ErrRestartRequested，立即進入下一輪切換至 Overlay
		err := runBase(cfg)
		if errors.Is(err, ErrRestartRequested) {
			time.Sleep(time.Second)
			continue
		}
		return err
	}
}

func runOverlayChild(binaryPath, webDistDir string, args []string) (int, error) {
	cmd := exec.Command(binaryPath, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	env := make([]string, 0, len(os.Environ())+2)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "WEB_DIST_DIR=") || strings.HasPrefix(kv, EnvOverlaySupervised+"=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "WEB_DIST_DIR="+webDistDir, EnvOverlaySupervised+"=1")
	cmd.Env = env

	if err := cmd.Start(); err != nil {
		return 1, fmt.Errorf("啟動熱更新執行檔失敗: %w", err)
	}

	// 將作業系統中止訊號轉發給子行程，確保資料庫安全關閉
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	doneCh := make(chan struct{})
	go func() {
		defer signal.Stop(sigCh)
		for {
			select {
			case sig := <-sigCh:
				if cmd.Process != nil {
					_ = cmd.Process.Signal(sig)
				}
			case <-doneCh:
				return
			}
		}
	}()

	waitErr := cmd.Wait()
	close(doneCh)
	if waitErr == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		return exitErr.ExitCode(), waitErr
	}
	return 1, waitErr
}

func sameFilePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}
