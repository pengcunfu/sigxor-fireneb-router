package agentcfg

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/fireneb/fireneb-router/internal/brand"
)

// backupRoot 返回配置快照的根目录：优先 BackupDir，其次用户「文档」目录下的
// FirenebRouter\agent-backup，不再放进用户主目录。
// 用户主目录下旧版留下的快照会在首次访问时整体迁移过来。
func backupRoot(opts SetupOptions) string {
	if dir := strings.TrimSpace(opts.BackupDir); dir != "" {
		return dir
	}
	docs := documentsDir(opts.Home)
	if docs == "" {
		// 取不到文档目录时退回旧位置，保证还原功能仍可用。
		return filepath.Join(opts.Home, ".fireneb-router", "agent-backup")
	}
	dir := filepath.Join(docs, brand.Binary, "agent-backup")
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		for _, legacy := range legacyBackupRoots(opts.Home) {
			if _, err := os.Stat(legacy); err != nil {
				continue
			}
			if err := migrateDir(legacy, dir); err == nil {
				cleanupEmptyDirs(legacy)
				break
			}
		}
	}
	return dir
}

// legacyBackupRoots 是旧版放在用户主目录下的快照根目录。
func legacyBackupRoots(home string) []string {
	return []string{filepath.Join(home, ".fireneb-router", "agent-backup")}
}

// migrateDir 把旧目录整体搬到新位置。同盘用 rename；跨盘（例如主目录在 C:、
// 文档目录重定向到 D:）rename 会失败，退回复制后删除旧目录。
func migrateDir(src, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyTree(src, dst); err != nil {
		_ = os.RemoveAll(dst)
		return err
	}
	return os.RemoveAll(src)
}

// copyTree 递归复制目录，用于跨盘迁移快照。
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600)
	})
}

// cleanupEmptyDirs 删除迁移后已经为空的旧快照目录（os.Remove 只删空目录）；
// legacyRoot 是 <home>/.fireneb-router/agent-backup 形式，连同其隐藏父目录一起清理。
func cleanupEmptyDirs(legacyRoot string) {
	_ = os.Remove(legacyRoot)
	_ = os.Remove(filepath.Dir(legacyRoot))
}
