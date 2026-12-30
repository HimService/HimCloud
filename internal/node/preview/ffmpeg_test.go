package preview

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFFmpegPlugin_DisabledAndUnavailable(t *testing.T) {
	disabled := FFmpegPlugin{Enabled: false, BinaryPath: "ffmpeg"}
	if disabled.Available() {
		t.Fatalf("未啟用時 Available() 應回傳 false")
	}
	if _, err := disabled.EnsureVideoThumbnail(context.Background(), "dummy.mp4", t.TempDir(), "obj-1", 480); err == nil {
		t.Fatalf("未啟用時 EnsureVideoThumbnail 應回傳錯誤")
	}

	missing := FFmpegPlugin{Enabled: true, BinaryPath: "definitely-not-existing-ffmpeg-binary-xyz"}
	if missing.Available() {
		t.Fatalf("找不到執行檔時 Available() 應回傳 false")
	}
}

func TestFFmpegPlugin_InvalidObjectIDAndCacheHit(t *testing.T) {
	p := FFmpegPlugin{Enabled: true, BinaryPath: "ffmpeg"}
	dir := t.TempDir()

	for _, badID := range []string{"", ".", ".."} {
		if _, err := p.EnsureVideoThumbnail(context.Background(), "dummy.mp4", dir, badID, 480); err == nil {
			t.Fatalf("無效物件識別碼 %q 應回傳錯誤", badID)
		}
	}

	// 若預覽快取檔已存在，應直接命中快取而無須呼叫外部 FFmpeg
	cached := filepath.Join(dir, "video-123_vid.jpg")
	if err := os.WriteFile(cached, []byte("fake-jpeg"), 0o644); err != nil {
		t.Fatalf("寫入測試快取檔失敗: %v", err)
	}
	got, err := p.EnsureVideoThumbnail(context.Background(), "non-existent.mp4", dir, "video-123", 480)
	if err != nil {
		t.Fatalf("快取命中不應回傳錯誤: %v", err)
	}
	if got != cached {
		t.Fatalf("預期快取路徑 %q，實際得到 %q", cached, got)
	}
}
