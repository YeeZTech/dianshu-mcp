package publish

import (
	"archive/zip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestZipDirectory 打包目录后 zip 内应保留相对路径（统一用 /），并跳过非普通文件。
func TestZipDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.csv"), []byte("a,b\n1,2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "b.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	zipPath, cleanup, err := zipDirectory(dir)
	if err != nil {
		t.Fatalf("zipDirectory: %v", err)
	}
	defer cleanup()
	if !strings.HasSuffix(zipPath, ".zip") {
		t.Fatalf("zipPath = %s", zipPath)
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "a.csv,sub/b.txt" {
		t.Fatalf("zip 内文件名 = %v", names)
	}

	cleanup()
	if _, err := os.Stat(zipPath); !os.IsNotExist(err) {
		t.Fatalf("cleanup 后 zip 仍存在: %v", err)
	}
}

// TestZipDirectoryRejectsSymlink 源目录包含符号链接时应拒绝（避免审的和发的不是同一份）。
func TestZipDirectoryRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a.txt", filepath.Join(dir, "link.txt")); err != nil {
		t.Skipf("当前系统不支持创建符号链接: %v", err)
	}
	if _, _, err := zipDirectory(dir); err == nil || !strings.Contains(err.Error(), "符号链接") {
		t.Fatalf("应拒绝含符号链接的目录，got %v", err)
	}
}
