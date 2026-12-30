package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// MachineCopy copies a stopped installation, never merging with a live tree.
// The manifest is outside payload so every source file is covered.
func MachineCopy(src, dst string, restore bool) error {
	root, e := filepath.EvalSymlinks(src)
	if e != nil {
		return e
	}
	root, e = filepath.Abs(root)
	if e != nil {
		return e
	}
	parent, e := filepath.EvalSymlinks(filepath.Dir(dst))
	if e != nil {
		return e
	}
	dest, e := filepath.Abs(filepath.Join(parent, filepath.Base(dst)))
	if e != nil {
		return e
	}
	if rel, err := filepath.Rel(root, dest); err == nil && filepath.IsLocal(rel) {
		return fmt.Errorf("destination must be outside source")
	}
	var expected map[string]string
	if restore {
		b, e := os.ReadFile(filepath.Join(root, "mycloud-machine-v1.json"))
		if e != nil {
			return e
		}
		if e = json.Unmarshal(b, &expected); e != nil || len(expected) == 0 {
			return fmt.Errorf("invalid machine manifest")
		}
		root = filepath.Join(root, "payload")
	}
	info, e := os.Lstat(root)
	if e != nil {
		return e
	}
	if !info.IsDir() {
		return fmt.Errorf("source must be a directory")
	}
	if e = os.Mkdir(dest, 0700); e != nil {
		return e
	}
	marker := filepath.Join(dest, ".mycloud-incomplete")
	if e = os.WriteFile(marker, []byte("Do not start this installation"), 0600); e != nil {
		return e
	}
	out := dest
	if !restore {
		out = filepath.Join(dest, "payload")
		if e = os.Mkdir(out, 0700); e != nil {
			return e
		}
	}
	actual := map[string]string{}
	walk := func(base, target string, verify bool) error {
		count := 0
		err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if path == base {
				return nil
			}
			rel, e := filepath.Rel(base, path)
			if e != nil {
				return e
			}
			key := filepath.ToSlash(rel)
			if verify && base == dest && key == ".mycloud-incomplete" {
				return nil
			}
			if key == ".mycloud-incomplete" || strings.HasSuffix(key, ".db-wal") || strings.HasSuffix(key, ".db-shm") {
				return fmt.Errorf("incomplete or active database: %s", key)
			}
			to := filepath.Join(target, rel)
			if d.IsDir() {
				if verify {
					return nil
				}
				return os.Mkdir(to, 0700)
			}
			stat, e := d.Info()
			if e != nil {
				return e
			}
			if !stat.Mode().IsRegular() {
				return fmt.Errorf("unsupported entry %s", key)
			}
			f, e := os.Open(path)
			if e != nil {
				return e
			}
			defer f.Close()
			h := sha256.New()
			if verify {
				_, e = io.Copy(h, f)
			} else {
				w, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600|stat.Mode().Perm()&0100)
				if err != nil {
					return err
				}
				_, e = io.Copy(io.MultiWriter(h, w), f)
				if e == nil {
					e = w.Sync()
				}
				if err = w.Close(); e == nil {
					e = err
				}
			}
			if e != nil {
				return e
			}
			sum := fmt.Sprintf("%x", h.Sum(nil))
			if verify && actual[key] != sum || restore && expected[key] != sum {
				return fmt.Errorf("checksum mismatch: %s", key)
			}
			actual[key] = sum
			count++
			return nil
		})
		if err != nil {
			return err
		}
		if count == 0 || verify && count != len(actual) || restore && count != len(expected) {
			return fmt.Errorf("machine inventory mismatch")
		}
		return nil
	}
	if e = walk(root, out, false); e != nil {
		return e
	}
	if e = walk(root, "", true); e != nil {
		return e
	}
	if e = walk(out, "", true); e != nil {
		return e
	}
	if !restore {
		b, e := json.Marshal(actual)
		if e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(dest, "mycloud-machine-v1.json"), b, 0600); e != nil {
			return e
		}
	}
	return os.Remove(marker)
}
