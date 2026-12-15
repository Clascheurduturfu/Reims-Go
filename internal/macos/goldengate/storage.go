package goldengate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func validateStorageRoot(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", nil
	}
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("VM storage folder %q must be an absolute path", raw)
	}
	if info, err := os.Stat(p); err == nil && !info.IsDir() {
		return "", fmt.Errorf("VM storage folder %q is not a directory", p)
	}
	return p, nil
}

func resolveStorageDir(regDir, customRoot, vmName string) (storageDir string, isCustom bool, err error) {
	if customRoot == "" {
		return regDir, false, nil
	}
	target := filepath.Join(customRoot, vmName)
	if samePathFold(target, regDir) {
		return regDir, false, nil
	}
	for _, existing := range []string{
		filepath.Join(target, "disks", "current.qcow2"),
		filepath.Join(target, "dev-test", "dev-test.qcow2"),
	} {
		if _, statErr := os.Stat(existing); statErr == nil {
			return "", false, fmt.Errorf("destination folder %s already contains a VM disk (%s)", target, existing)
		}
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return "", false, fmt.Errorf("create VM storage folder %s: %w", target, err)
	}
	return target, true, nil
}

func cleanupCustomStorageDir(p ggProfile) {
	dir := strings.TrimSpace(p.StorageDir)
	if dir == "" {
		return
	}
	if p.SourceDir != "" && samePathFold(dir, p.SourceDir) {
		return
	}
	switch p.ImportMode {
	case "ipsw", "copy", "overlay":
		_ = os.RemoveAll(dir)
	}
}

func errIfStorageOverlap(storageDir, sourceDir string) error {
	if storageDir == "" || sourceDir == "" {
		return nil
	}
	if samePathFold(storageDir, sourceDir) {
		return errors.New("VM storage folder cannot be the same as the imported source folder")
	}
	return nil
}
