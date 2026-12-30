package syncclient

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const ignoreFileName = ".mycloudignore"

// IgnoreMatcher 負責載入並比對 .mycloudignore 忽略規則（支援註解、目錄結尾 / 與通配符 *）。
type IgnoreMatcher struct {
	patterns []string
}

// LoadIgnoreMatcher 從同步根目錄載入 .mycloudignore，並內建常見系統與開發暫存檔排除規則。
func LoadIgnoreMatcher(rootDir string) *IgnoreMatcher {
	m := &IgnoreMatcher{
		patterns: []string{
			stateFileName,
			ignoreFileName,
			".DS_Store",
			"Thumbs.db",
			"desktop.ini",
			"*.tmp",
			"*.part",
			"*.swp",
		},
	}
	f, err := os.Open(filepath.Join(rootDir, ignoreFileName))
	if err != nil {
		return m
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m.patterns = append(m.patterns, filepath.ToSlash(line))
	}
	return m
}

// Match 判斷相對於同步根目錄的路徑（slash 分隔）是否應被忽略。
func (m *IgnoreMatcher) Match(relPath string, isDir bool) bool {
	if m == nil {
		return false
	}
	rel := strings.Trim(filepath.ToSlash(relPath), "/")
	if rel == "" {
		return false
	}
	base := path.Base(rel)
	segments := strings.Split(rel, "/")

	for _, raw := range m.patterns {
		p := strings.TrimPrefix(raw, "/")
		dirOnly := strings.HasSuffix(p, "/")
		p = strings.TrimSuffix(p, "/")
		if p == "" {
			continue
		}
		if dirOnly && !isDir {
			// 目錄規則亦需忽略該目錄下的所有子檔案
			for _, seg := range segments[:len(segments)-1] {
				if ok, _ := path.Match(p, seg); ok {
					return true
				}
			}
			continue
		}
		if strings.Contains(p, "/") {
			if ok, _ := path.Match(p, rel); ok {
				return true
			}
			if strings.HasPrefix(rel, p+"/") {
				return true
			}
		} else {
			if ok, _ := path.Match(p, base); ok {
				return true
			}
			for _, seg := range segments {
				if ok, _ := path.Match(p, seg); ok {
					return true
				}
			}
		}
	}
	return false
}
