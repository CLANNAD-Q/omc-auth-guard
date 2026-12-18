package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fixture builds an auth dir that mixes real credentials with the kinds of
// files that showed up as "Unknown" / "module" in OAuth management.
func fixture(t *testing.T) (auth, data string) {
	t.Helper()
	root := t.TempDir()
	auth, data = filepath.Join(root, "auth"), filepath.Join(root, "plugins", id)
	write(t, filepath.Join(auth, "workbuddy-a.json"), `{"type":"workbuddy","uid":"a"}`)
	write(t, filepath.Join(auth, "agy-relay-me@example.com.json"), `{"type":"agy-relay","home":"/root/.cli-proxy-api/.agy-relay-accounts/account-1"}`)
	write(t, filepath.Join(auth, "notype.json"), `{"cached":true}`)
	write(t, filepath.Join(auth, "broken.json"), `not json`)
	write(t, filepath.Join(auth, ".workbuddy-oauth-denials.json"), `{"accounts":{}}`)
	write(t, filepath.Join(auth, ".workbuddy-oauth-state.key"), `secret`)
	write(t, filepath.Join(auth, "codex.json.lock"), ``)
	write(t, filepath.Join(auth, ".agy-relay-accounts", "account-1", ".gemini", "config.json"), `{}`)
	write(t, filepath.Join(auth, ".agy-relay-accounts", "account-1", ".gemini", "package.json"), `{"type":"module"}`)
	if err := os.MkdirAll(filepath.Join(auth, "empty-dir", "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	return auth, data
}

func newTestService(auth, data string) *service {
	return &service{authDir: auth, dataDir: data, now: func() time.Time { return time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC) }}
}

func TestNewServiceResolvesDirectories(t *testing.T) {
	t.Setenv("OMC_AUTH_GUARD_AUTH_DIR", filepath.Join(t.TempDir(), "auth"))
	t.Setenv("OMC_AUTH_GUARD_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	s := newService()
	if s == nil || s.authDir == "" || s.dataDir == "" || s.now == nil {
		t.Fatalf("newService must resolve both directories: %+v", s)
	}
}

func TestScanFlagsOnlyEntriesThatAreNotAccounts(t *testing.T) {
	auth, _ := fixture(t)
	report, err := scanAuthDir(auth, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if report.Valid != 2 {
		t.Fatalf("expected 2 valid credentials, got %d", report.Valid)
	}
	got := map[string]finding{}
	for _, f := range report.Findings {
		got[f.ID] = f
	}
	want := map[string]string{
		".workbuddy-oauth-denials.json": kindHidden,
		"broken.json":                   kindNoType,
		"notype.json":                   kindNoType,
		".agy-relay-accounts":           kindNested,
	}
	if len(got) != len(want) {
		t.Fatalf("unexpected findings: %+v", report.Findings)
	}
	for name, kind := range want {
		if got[name].Kind != kind {
			t.Fatalf("%s: want %s, got %+v", name, kind, got[name])
		}
	}
	nested := got[".agy-relay-accounts"]
	if nested.Count != 2 || nested.CanIsolate || !nested.Referenced {
		t.Fatalf("nested dir must be advisory only and flagged as referenced: %+v", nested)
	}
	if !got["notype.json"].CanIsolate || !got[".workbuddy-oauth-denials.json"].CanIsolate {
		t.Fatalf("files must be isolatable: %+v", got)
	}
	if _, ok := got["workbuddy-a.json"]; ok {
		t.Fatal("a real credential must never be flagged")
	}
	if _, ok := got["empty-dir"]; ok {
		t.Fatal("a directory without JSON files must not be flagged")
	}
}

func TestIsolateRestorePurge(t *testing.T) {
	auth, data := fixture(t)
	s := newTestService(auth, data)

	moved, failed, err := s.isolate([]string{"notype.json", ".workbuddy-oauth-denials.json"})
	if err != nil || moved != 2 || len(failed) != 0 {
		t.Fatalf("isolate: moved=%d failed=%v err=%v", moved, failed, err)
	}
	for _, name := range []string{"notype.json", ".workbuddy-oauth-denials.json"} {
		if _, err := os.Stat(filepath.Join(auth, name)); !os.IsNotExist(err) {
			t.Fatalf("%s should have left the auth dir", name)
		}
	}
	items := s.listIsolated()
	if len(items) != 2 {
		t.Fatalf("expected 2 isolated items, got %+v", items)
	}
	var target isolated
	for _, item := range items {
		if item.Original == "notype.json" {
			target = item
		}
	}
	if err := s.restore(target.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(auth, "notype.json")); string(got) != `{"cached":true}` {
		t.Fatalf("restored content differs: %q", got)
	}
	if err := s.restore(target.ID); err == nil {
		t.Fatal("restoring twice must fail")
	}
	left := s.listIsolated()
	if len(left) != 1 {
		t.Fatalf("expected one item left, got %+v", left)
	}
	if err := s.purge(left[0].ID); err != nil {
		t.Fatal(err)
	}
	if len(s.listIsolated()) != 0 {
		t.Fatal("purge must remove the isolated copy")
	}
}

func TestIsolateRefusesCredentialsDirectoriesAndTraversal(t *testing.T) {
	auth, data := fixture(t)
	s := newTestService(auth, data)
	ids := []string{"workbuddy-a.json", ".agy-relay-accounts", "../outside.json", "/etc/passwd", "empty-dir", ""}
	moved, failed, err := s.isolate(ids)
	if err != nil || moved != 0 || len(failed) != len(ids) {
		t.Fatalf("nothing may be isolated: moved=%d failed=%v err=%v", moved, failed, err)
	}
	if _, err := os.Stat(filepath.Join(auth, "workbuddy-a.json")); err != nil {
		t.Fatal("a real credential was touched")
	}
}

func TestRestoreDoesNotOverwriteAndRejectsBadIDs(t *testing.T) {
	auth, data := fixture(t)
	s := newTestService(auth, data)
	if _, _, err := s.isolate([]string{"notype.json"}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(auth, "notype.json"), `{"new":true}`)
	if err := s.restore(s.listIsolated()[0].ID); err == nil || !strings.Contains(err.Error(), "同名") {
		t.Fatalf("restore must not overwrite an existing file: %v", err)
	}
	for _, bad := range []string{"", "..", "../x", "20261218-120000-zzzzzz", "20261218-120000-abcdef/../../x"} {
		if s.restore(bad) == nil || s.purge(bad) == nil {
			t.Fatalf("bad id %q must be rejected", bad)
		}
	}
}

func TestRestoreFailsCleanlyWhenIsolatedFileIsGone(t *testing.T) {
	auth, data := fixture(t)
	s := newTestService(auth, data)
	if _, failed, err := s.isolate([]string{"notype.json"}); err != nil || len(failed) != 0 {
		t.Fatalf("isolate failed: %v %v", failed, err)
	}
	qid := s.listIsolated()[0].ID
	if err := os.Remove(filepath.Join(s.isolationDir(qid), "file")); err != nil {
		t.Fatal(err)
	}
	if err := s.restore(qid); err == nil || !strings.Contains(err.Error(), "丢失") {
		t.Fatalf("restore must report a missing isolated file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(auth, "notype.json")); !os.IsNotExist(err) {
		t.Fatal("failed restore must not create a file in the auth dir")
	}
}

func TestRestoreRefusedWhenAuthDirIsGone(t *testing.T) {
	auth, data := fixture(t)
	s := newTestService(auth, data)
	if _, failed, err := s.isolate([]string{"notype.json"}); err != nil || len(failed) != 0 {
		t.Fatalf("isolate failed: %v %v", failed, err)
	}
	qid := s.listIsolated()[0].ID
	if err := os.RemoveAll(auth); err != nil {
		t.Fatal(err)
	}
	if err := s.restore(qid); err == nil || !strings.Contains(err.Error(), "认证目录") {
		t.Fatalf("restore must refuse when the auth dir is gone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.isolationDir(qid), "file")); err != nil {
		t.Fatal("the isolated copy must survive a refused restore")
	}
}

func TestIsolateIDsAreUniqueWithinOneSecond(t *testing.T) {
	auth, data := fixture(t)
	s := newTestService(auth, data)
	ids := []string{}
	for i := 0; i < 12; i++ {
		name := fmt.Sprintf("c%02d.json", i)
		write(t, filepath.Join(auth, name), `{"x":1}`)
		ids = append(ids, name)
	}
	moved, failed, err := s.isolate(ids)
	if err != nil || moved != 12 || len(failed) != 0 {
		t.Fatalf("all 12 must isolate: moved=%d failed=%v err=%v", moved, failed, err)
	}
	items := s.listIsolated()
	seen := map[string]bool{}
	for _, item := range items {
		if seen[item.ID] {
			t.Fatalf("duplicate isolation id %s", item.ID)
		}
		seen[item.ID] = true
	}
	if len(items) != 12 {
		t.Fatalf("expected 12 isolated items, got %d", len(items))
	}
}

func TestDataDirInsideAuthDirIsRefused(t *testing.T) {
	auth, _ := fixture(t)
	s := newTestService(auth, filepath.Join(auth, "guard"))
	if _, _, err := s.isolate([]string{"notype.json"}); err == nil {
		t.Fatal("isolating into the auth dir would be rescanned by CPA and must be refused")
	}
}

func TestIgnoreIsPersistedAndFlagged(t *testing.T) {
	auth, data := fixture(t)
	s := newTestService(auth, data)
	resp := s.manage(request{Method: "POST", Path: management + "/ignore", Body: []byte(`{"ids":["notype.json"],"ignore":true}`)})
	if resp.StatusCode != 200 {
		t.Fatalf("ignore failed: %s", resp.Body)
	}
	resp = s.manage(request{Method: "GET", Path: management + "/scan"})
	var out scanResponse
	if resp.StatusCode != 200 || json.Unmarshal(resp.Body, &out) != nil {
		t.Fatalf("scan failed: %s", resp.Body)
	}
	for _, f := range out.Findings {
		if f.ID == "notype.json" && !f.Ignored {
			t.Fatal("ignored finding must be flagged")
		}
		if f.ID == "broken.json" && f.Ignored {
			t.Fatal("other findings must stay visible")
		}
	}
}

func TestHTTPRequiresConfirmation(t *testing.T) {
	auth, data := fixture(t)
	s := newTestService(auth, data)
	for _, path := range []string{"/isolate", "/purge"} {
		resp := s.manage(request{Method: "POST", Path: management + path, Body: []byte(`{"ids":["notype.json"],"id":"20261218-120000-abcdef"}`)})
		if resp.StatusCode != 400 {
			t.Fatalf("%s without confirm must be rejected, got %d", path, resp.StatusCode)
		}
	}
	if _, err := os.Stat(filepath.Join(auth, "notype.json")); err != nil {
		t.Fatal("file must stay in place without confirmation")
	}
}

func TestResolveAuthDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv("OMC_AUTH_GUARD_AUTH_DIR", filepath.Join(root, "from-env"))
	if got := resolveAuthDir(); got != filepath.Join(root, "from-env") {
		t.Fatalf("env override ignored: %s", got)
	}
	config := filepath.Join(root, "config.yaml")
	absolute := filepath.Join(root, "abs-auth")
	write(t, config, "host: 0.0.0.0\nremote-management:\n  auth-dir: nested-ignored\nauth-dir: \""+filepath.ToSlash(absolute)+"\" # comment\n")
	if got := authDirFromConfig(config); got != absolute {
		t.Fatalf("top-level auth-dir not parsed: %q", got)
	}
	write(t, config, "auth-dir: relative/auth\n")
	if got := authDirFromConfig(config); got != filepath.Join(root, "relative", "auth") {
		t.Fatalf("relative auth-dir must resolve against the config: %q", got)
	}
	write(t, config, "auth-dir: >-\n  "+filepath.ToSlash(absolute)+"\nhost: 127.0.0.1\n")
	if got := authDirFromConfig(config); got != absolute {
		t.Fatalf("block scalar auth-dir not parsed: %q", got)
	}
	oauth := filepath.Join(root, "oauth-auth")
	write(t, config, "oauth:\n  auth-dir: "+filepath.ToSlash(oauth)+"\n  providers: {}\n")
	if got := authDirFromConfig(config); got != oauth {
		t.Fatalf("oauth section auth-dir not parsed: %q", got)
	}
	write(t, config, "other:\n  auth-dir: /should/not/match\n")
	if got := authDirFromConfig(config); got != "" {
		t.Fatalf("unrelated nested auth-dir must be ignored: %q", got)
	}
	if got := authDirFromConfig(filepath.Join(root, "missing.yaml")); got != "" {
		t.Fatalf("missing config must yield nothing: %q", got)
	}
}

func TestRegisterAndRoutes(t *testing.T) {
	auth, data := fixture(t)
	s := newTestService(auth, data)
	var env envelope
	if json.Unmarshal(s.dispatch("plugin.register", nil), &env) != nil || !env.OK {
		t.Fatal("plugin.register failed")
	}
	if !strings.Contains(string(env.Result), `"Version":"`+version+`"`) {
		t.Fatalf("version missing from registration: %s", env.Result)
	}
	if resp := s.handle(request{Method: "GET", Path: resources + "ui"}); resp.StatusCode != 200 || !strings.Contains(string(resp.Body), "凭证卫士") {
		t.Fatalf("ui not served: %d", resp.StatusCode)
	}
	if resp := s.handle(request{Method: "GET", Path: management + "/nope"}); resp.StatusCode != 404 {
		t.Fatalf("unknown route must be 404, got %d", resp.StatusCode)
	}
}
