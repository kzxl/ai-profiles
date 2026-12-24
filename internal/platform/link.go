package platform

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Link makes path point at target: a junction for directories (no admin needed
// on Windows), otherwise a symlink, a hardlink, or a copy as last resort.
func Link(path, target string) (string, error) {
	if _, err := os.Lstat(path); err == nil {
		return "exists", nil
	}
	fi, err := os.Stat(target)
	if err != nil {
		return "missing-target", nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if fi.IsDir() {
		if runtime.GOOS == "windows" {
			if out, err := exec.Command("cmd", "/c", "mklink", "/J", path, target).CombinedOutput(); err != nil {
				return "", errors.New("mklink /J: " + strings.TrimSpace(string(out)))
			}
			return "junction", nil
		}
		return "symlink", os.Symlink(target, path)
	}
	if os.Symlink(target, path) == nil {
		return "symlink", nil
	}
	if os.Link(target, path) == nil {
		return "hardlink", nil
	}
	return "copy", copyFile(target, path)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func isLink(fi fs.FileInfo) bool {
	// Junctions are reported as ModeIrregular since Go 1.23.
	return fi.Mode()&fs.ModeSymlink != 0 || fi.Mode()&fs.ModeIrregular != 0
}

// LinkState returns absent, broken, junction, symlink or plain.
func LinkState(path string) string {
	fi, err := os.Lstat(path)
	if err != nil {
		return "absent"
	}
	if !isLink(fi) {
		return "plain"
	}
	if _, err := os.Stat(path); err != nil {
		return "broken"
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return "symlink"
	}
	return "junction"
}

// RemoveTree deletes dir, unlinking links first so the delete never walks into
// a shared target.
func RemoveTree(dir string) error {
	var links []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		if fi, lerr := os.Lstat(p); lerr == nil && isLink(fi) {
			links = append(links, p)
			if d.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
	for i := len(links) - 1; i >= 0; i-- {
		if err := os.Remove(links[i]); err != nil {
			return err
		}
	}
	return os.RemoveAll(dir)
}
