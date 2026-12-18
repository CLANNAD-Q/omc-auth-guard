package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var isolatedID = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9a-f]{6}$`)

type isolated struct {
	ID       string    `json:"id"`
	Original string    `json:"original"`
	Kind     string    `json:"kind"`
	Size     int64     `json:"size"`
	At       time.Time `json:"at"`
}

type guardState struct {
	Ignored []string `json:"ignored"`
}

func (s *service) statePath() string             { return filepath.Join(s.dataDir, "state.json") }
func (s *service) isolationRoot() string         { return filepath.Join(s.dataDir, "isolated") }
func (s *service) isolationDir(id string) string { return filepath.Join(s.isolationRoot(), id) }

func (s *service) loadState() guardState {
	var state guardState
	if data, err := os.ReadFile(s.statePath()); err == nil {
		_ = json.Unmarshal(data, &state)
	}
	return state
}

func (s *service) ignoredSet() map[string]bool {
	set := map[string]bool{}
	for _, id := range s.loadState().Ignored {
		set[id] = true
	}
	return set
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o600); err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}

func (s *service) saveIgnored(ids map[string]bool) error {
	state := guardState{Ignored: []string{}}
	for id, on := range ids {
		if on {
			state.Ignored = append(state.Ignored, id)
		}
	}
	sort.Strings(state.Ignored)
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return writeFileAtomic(s.statePath(), data)
}

// moveFile renames, falling back to copy+remove across filesystems (the auth
// dir and the plugin data dir are usually separate bind mounts).
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return os.Remove(src)
}

func (s *service) checkDataDir() error {
	if s.authDir == "" {
		return errors.New("无法确定认证目录")
	}
	if info, err := os.Stat(s.authDir); err != nil || !info.IsDir() {
		return errors.New("认证目录不存在或不可读")
	}
	if insideDir(s.dataDir, s.authDir) {
		return errors.New("隔离目录不能位于认证目录内，请通过 OMC_AUTH_GUARD_DATA_DIR 指定认证目录之外的路径")
	}
	return nil
}

type failedItem struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

// isolate moves the named findings out of the auth dir. Only entries the
// current scan reports as isolatable are accepted, so a real credential or an
// arbitrary path can never be moved through this call.
func (s *service) isolate(ids []string) (moved int, failed []failedItem, err error) {
	if err := s.checkDataDir(); err != nil {
		return 0, nil, err
	}
	report, err := scanAuthDir(s.authDir, nil, s.now())
	if err != nil {
		return 0, nil, errors.New("无法读取认证目录")
	}
	allowed := map[string]finding{}
	for _, f := range report.Findings {
		if f.CanIsolate {
			allowed[f.ID] = f
		}
	}
	for _, id := range ids {
		f, ok := allowed[id]
		if !ok {
			failed = append(failed, failedItem{id, "不是可隔离的可疑文件"})
			continue
		}
		suffix := make([]byte, 3)
		_, _ = rand.Read(suffix)
		qid := s.now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(suffix)
		dir := s.isolationDir(qid)
		// Mkdir rather than MkdirAll: a colliding random suffix must fail
		// loudly instead of silently overwriting the earlier record.
		if err := os.MkdirAll(s.isolationRoot(), 0o700); err != nil {
			failed = append(failed, failedItem{id, "无法创建隔离目录"})
			continue
		}
		if err := os.Mkdir(dir, 0o700); err != nil {
			_, _ = rand.Read(suffix)
			qid = s.now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(suffix)
			dir = s.isolationDir(qid)
			if err := os.Mkdir(dir, 0o700); err != nil {
				failed = append(failed, failedItem{id, "无法创建隔离目录"})
				continue
			}
		}
		// Write metadata before moving the file so an isolated file never
		// exists without the record needed to restore it.
		meta, _ := json.Marshal(isolated{ID: qid, Original: f.Name, Kind: f.Kind, Size: f.Size, At: s.now().UTC()})
		if err := writeFileAtomic(filepath.Join(dir, "meta.json"), meta); err != nil {
			_ = os.RemoveAll(dir)
			failed = append(failed, failedItem{id, "无法写入隔离元数据"})
			continue
		}
		if err := moveFile(filepath.Join(s.authDir, f.Name), filepath.Join(dir, "file")); err != nil {
			_ = os.RemoveAll(dir)
			failed = append(failed, failedItem{id, "移动文件失败"})
			continue
		}
		moved++
	}
	return moved, failed, nil
}

func (s *service) listIsolated() []isolated {
	items := []isolated{}
	entries, err := os.ReadDir(s.isolationRoot())
	if err != nil {
		return items
	}
	for _, entry := range entries {
		if !entry.IsDir() || !isolatedID.MatchString(entry.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.isolationDir(entry.Name()), "meta.json"))
		if err != nil {
			continue
		}
		var item isolated
		if json.Unmarshal(data, &item) != nil || item.ID != entry.Name() {
			continue
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].At.After(items[j].At) })
	return items
}

func validOriginal(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name && !strings.ContainsAny(name, `/\`)
}

func (s *service) restore(qid string) error {
	if !isolatedID.MatchString(qid) {
		return errors.New("无效的隔离编号")
	}
	data, err := os.ReadFile(filepath.Join(s.isolationDir(qid), "meta.json"))
	if err != nil {
		return errors.New("找不到该隔离记录")
	}
	var item isolated
	if json.Unmarshal(data, &item) != nil || !validOriginal(item.Original) {
		return errors.New("隔离记录已损坏")
	}
	src := filepath.Join(s.isolationDir(qid), "file")
	if _, err := os.Lstat(src); err != nil {
		return errors.New("隔离文件已丢失")
	}
	if err := s.checkDataDir(); err != nil {
		return err
	}
	target := filepath.Join(s.authDir, item.Original)
	if _, err := os.Lstat(target); err == nil {
		return fmt.Errorf("认证目录中已存在同名文件 %s", item.Original)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return errors.New("无法检查原位置")
	}
	if err := moveFile(src, target); err != nil {
		return errors.New("恢复文件失败")
	}
	_ = os.RemoveAll(s.isolationDir(qid))
	return nil
}

func (s *service) purge(qid string) error {
	if !isolatedID.MatchString(qid) {
		return errors.New("无效的隔离编号")
	}
	dir := s.isolationDir(qid)
	if _, err := os.Stat(dir); err != nil {
		return errors.New("找不到该隔离记录")
	}
	return os.RemoveAll(dir)
}
