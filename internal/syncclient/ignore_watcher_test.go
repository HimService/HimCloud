package syncclient

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIgnoreMatcher(t *testing.T) {
	dir := t.TempDir()
	content := "# 註解\nnode_modules/\n*.log\nsecret/keys.txt\n"
	if err := os.WriteFile(filepath.Join(dir, ".mycloudignore"), []byte(content), 0o644); err != nil {
		t.Fatalf("寫入 .mycloudignore 失敗: %v", err)
	}
	m := LoadIgnoreMatcher(dir)

	cases := []struct {
		rel   string
		isDir bool
		want  bool
	}{
		{"node_modules", true, true},
		{"node_modules/pkg/index.js", false, true},
		{"app.log", false, true},
		{"logs/debug.log", false, true},
		{"secret/keys.txt", false, true},
		{"src/main.go", false, false},
		{".DS_Store", false, true},
	}
	for _, tc := range cases {
		if got := m.Match(tc.rel, tc.isDir); got != tc.want {
			t.Errorf("Match(%q, dir=%v) = %v, want %v", tc.rel, tc.isDir, got, tc.want)
		}
	}
}
