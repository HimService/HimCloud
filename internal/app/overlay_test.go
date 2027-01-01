package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/mycloud/mycloud/internal/shared/config"
)

func TestResolveActiveOverlayAndClear(t *testing.T) {
	root := t.TempDir()
	tag := "main-abc1234"
	relDir := filepath.Join(root, "releases", tag)
	webDir := filepath.Join(relDir, "web", "dist")
	if err := os.MkdirAll(webDir, 0o755); err != nil {
		t.Fatal(err)
	}

	binName := "mycloud"
	if runtime.GOOS == "windows" {
		binName = "mycloud.exe"
	}
	if err := os.WriteFile(filepath.Join(relDir, binName), []byte("stub-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html>ok</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "current.txt"), []byte(tag+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	target, ok := ResolveActiveOverlay(root, runtime.GOOS)
	if !ok || target == nil {
		t.Fatalf("預期偵測到有效 Overlay 目標")
	}
	if target.Tag != tag {
		t.Fatalf("Tag 不符：預期 %s，實際 %s", tag, target.Tag)
	}

	// 阻擋路徑穿越的 current.txt
	if err := os.WriteFile(filepath.Join(root, "current.txt"), []byte("../evil\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := ResolveActiveOverlay(root, runtime.GOOS); ok {
		t.Fatalf("不應接受含 .. 的非法 current.txt")
	}

	// 清除後應回傳 false
	if err := os.WriteFile(filepath.Join(root, "current.txt"), []byte(tag+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ClearActiveOverlay(root)
	if _, ok := ResolveActiveOverlay(root, runtime.GOOS); ok {
		t.Fatalf("清除 Overlay 後不應再回傳有效目標")
	}
}

func TestRunWithOverlaySupervisor_SupervisedPassThrough(t *testing.T) {
	t.Setenv(EnvEntrypointSupervised, "1")
	called := false
	err := RunWithOverlaySupervisor(config.Default(), nil, func(_ *config.Config) error {
		called = true
		return ErrRestartRequested
	})
	if !called || err != ErrRestartRequested {
		t.Fatalf("由 entrypoint.sh 監督時應直接透傳 ErrRestartRequested，called=%v err=%v", called, err)
	}
}
