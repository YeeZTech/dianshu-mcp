// 源数据与封面快照：用于确认“用户审过的内容”与真正发布的内容一致。
//
// Author: zhyyao
package publish

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// SnapshotSource 扫描源文件（或目录）并计算指纹。
// 目录按文件名排序遍历；遇到符号链接直接拒绝，避免“审的是链接、发的是目标”。
func SnapshotSource(source string) (*SourceSnapshot, error) {
	info, err := os.Stat(source)
	if err != nil {
		return nil, fmt.Errorf("源数据不存在或无法访问：%s（%v）", source, err)
	}
	abs, err := filepath.Abs(source)
	if err == nil {
		source = abs
	}
	if !info.IsDir() {
		h := sha256.New()
		_, _ = fmt.Fprintf(h, "%s|%d|%d\n", filepath.Base(source), info.Size(), info.ModTime().UnixNano())
		return &SourceSnapshot{
			SourceType: "file",
			FileCount:  1,
			Bytes:      info.Size(),
			Digest:     hex.EncodeToString(h.Sum(nil)),
		}, nil
	}

	h := sha256.New()
	fileCount := 0
	var total int64
	walkErr := filepath.WalkDir(source, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == source {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("源目录里包含符号链接：%s（请先移走或换成实体文件再发布）", path)
		}
		if d.IsDir() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		_, _ = fmt.Fprintf(h, "%s|%d|%d\n", rel, fi.Size(), fi.ModTime().UnixNano())
		fileCount++
		total += fi.Size()
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	if fileCount == 0 {
		return nil, fmt.Errorf("目录里没有可发布的文件：%s", source)
	}
	return &SourceSnapshot{
		SourceType: "directory",
		FileCount:  fileCount,
		Bytes:      total,
		Digest:     hex.EncodeToString(h.Sum(nil)),
	}, nil
}

// FingerprintCovers 计算封面列表指纹。
func FingerprintCovers(items []CoverItem) string {
	h := sha256.New()
	for _, c := range items {
		if c.Kind == "url" {
			_, _ = fmt.Fprintf(h, "url|%s\n", c.Value)
			continue
		}
		size := int64(-1)
		mtime := int64(-1)
		if st, err := os.Stat(c.Value); err == nil {
			size = st.Size()
			mtime = st.ModTime().UnixNano()
		}
		_, _ = fmt.Fprintf(h, "file|%s|%d|%d\n", c.Value, size, mtime)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// NormalizeTags 把用户输入的标签统一成平台要求的分号分隔格式。
// 平台后端只会补尾部分号，不认逗号；传 "a,b" 会存成一个标签。
func NormalizeTags(input string) string {
	parts := strings.FieldsFunc(input, func(r rune) bool {
		switch r {
		case ',', '，', ';', '；', '、', '\r', '\n':
			return true
		}
		return false
	})
	seen := make(map[string]bool)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, ";")
}
