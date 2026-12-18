package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	kindHidden = "hidden_state"
	kindNoType = "no_type"
	kindNested = "nested_dir"

	maxCredentialBytes = 4 << 20
	maxNestedFiles     = 5000
	maxNestedDepth     = 16
)

// finding is one entry CLIProxyAPI would load as a credential although it is
// not an account. ID is the slash-separated path relative to the auth dir.
type finding struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Name       string    `json:"name"`
	Size       int64     `json:"size"`
	Count      int       `json:"count,omitempty"`
	ModTime    time.Time `json:"mod_time"`
	Reason     string    `json:"reason"`
	Hint       string    `json:"hint"`
	CanIsolate bool      `json:"can_isolate"`
	Referenced bool      `json:"referenced,omitempty"`
	Ignored    bool      `json:"ignored,omitempty"`
}

type scanReport struct {
	AuthDir   string    `json:"auth_dir"`
	Valid     int       `json:"valid"`
	Findings  []finding `json:"findings"`
	Truncated bool      `json:"truncated,omitempty"`
	ScannedAt time.Time `json:"scanned_at"`
}

// readCredential reports whether a top-level file is a real credential: a JSON
// object with a non-empty string "type". readable is false when the file could
// not be judged (too large or unreadable); such files are never flagged.
func readCredential(path string, size int64) (valid, readable bool, text string) {
	if size > maxCredentialBytes {
		return false, false, ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, false, ""
	}
	var object map[string]any
	if json.Unmarshal(data, &object) != nil {
		return false, true, ""
	}
	kind, _ := object["type"].(string)
	return strings.TrimSpace(kind) != "", true, string(data)
}

// countNested counts the .json files below root without following symlinks.
func countNested(root string) (count int, truncated bool) {
	rootDepth := strings.Count(filepath.Clean(root), string(filepath.Separator))
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if entry.IsDir() {
			if strings.Count(path, string(filepath.Separator))-rootDepth > maxNestedDepth {
				truncated = true
				return fs.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			count++
			if count >= maxNestedFiles {
				truncated = true
				return fs.SkipAll
			}
		}
		return nil
	})
	return count, truncated
}

func scanAuthDir(authDir string, ignored map[string]bool, now time.Time) (scanReport, error) {
	entries, err := os.ReadDir(authDir)
	if err != nil {
		return scanReport{}, err
	}
	report := scanReport{AuthDir: authDir, Findings: []finding{}, ScannedAt: now.UTC()}
	var credentials []string
	var nested []finding
	for _, entry := range entries {
		name := entry.Name()
		if entry.Type()&fs.ModeSymlink != 0 {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		switch {
		case entry.IsDir():
			count, truncated := countNested(filepath.Join(authDir, name))
			if count == 0 {
				continue
			}
			report.Truncated = report.Truncated || truncated
			nested = append(nested, finding{
				ID: name, Kind: kindNested, Name: name, Count: count, ModTime: info.ModTime().UTC(),
				Reason: "子目录里有 .json 文件，CLIProxyAPI 递归扫描认证目录时可能把它们当成账号。",
				Hint:   "请让生成该目录的插件把数据目录放到认证目录之外（例如 plugins/ 下），然后重启 CPA。此项只提示，不提供一键隔离。",
			})
		case strings.EqualFold(filepath.Ext(name), ".json"):
			valid, readable, text := readCredential(filepath.Join(authDir, name), info.Size())
			if valid {
				report.Valid++
				credentials = append(credentials, text)
				continue
			}
			if !readable {
				continue
			}
			f := finding{ID: name, Kind: kindNoType, Name: name, Size: info.Size(), ModTime: info.ModTime().UTC(), CanIsolate: true,
				Reason: "没有有效的 type 字段，不是账号凭证，但 CPA 会把它列成「Unknown」。",
				Hint:   "确认不是自己手写的凭证后可以隔离；隔离不会删除内容，可随时恢复。"}
			if strings.HasPrefix(name, ".") {
				f.Kind = kindHidden
				f.Reason = "隐藏的 .json 状态或缓存文件，通常由某个插件写入，CPA 会把它列成「Unknown」。"
				f.Hint = "可以隔离。源插件重新写入时会再次出现，届时可选择「忽略」。"
			}
			report.Findings = append(report.Findings, f)
		}
	}
	for i := range nested {
		for _, text := range credentials {
			if strings.Contains(text, nested[i].Name) {
				nested[i].Referenced = true
				nested[i].Reason += " 已有凭证文件引用该目录，迁移时需要同步修改引用路径。"
				break
			}
		}
	}
	report.Findings = append(report.Findings, nested...)
	order := map[string]int{kindHidden: 0, kindNoType: 1, kindNested: 2}
	sort.SliceStable(report.Findings, func(i, j int) bool {
		a, b := report.Findings[i], report.Findings[j]
		if order[a.Kind] != order[b.Kind] {
			return order[a.Kind] < order[b.Kind]
		}
		return a.Name < b.Name
	})
	for i := range report.Findings {
		report.Findings[i].Ignored = ignored[report.Findings[i].ID]
	}
	return report, nil
}
