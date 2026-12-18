package main

import (
	"embed"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	id          = "omc-auth-guard"
	version     = "0.1.0"
	displayName = "凭证卫士"
	management  = "/v0/management/plugins/" + id
	resources   = "/v0/resource/plugins/" + id + "/"
)

//go:embed web/index.html web/app.js web/style.css web/mark.svg
var web embed.FS

type service struct {
	mu      sync.Mutex
	authDir string
	dataDir string
	now     func() time.Time
}

func newService() *service {
	return &service{authDir: resolveAuthDir(), dataDir: resolveDataDir(), now: time.Now}
}

type envelope struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *rpcError       `json:"error,omitempty"`
}
type rpcError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"http_status"`
}
type request struct {
	Method string
	Path   string
	Query  url.Values
	Body   []byte
}
type response struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}
type route struct{ Method, Path, Description string }

var routes = []route{
	{"GET", management + "/scan", "Scan the auth directory for entries that are not accounts"},
	{"GET", management + "/isolated", "List isolated files"},
	{"POST", management + "/isolate", "Move suspicious files out of the auth directory"},
	{"POST", management + "/restore", "Restore an isolated file"},
	{"POST", management + "/purge", "Delete an isolated file permanently"},
	{"POST", management + "/ignore", "Hide or unhide findings"},
}

func marshal(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func (s *service) dispatch(method string, raw []byte) (out []byte) {
	defer func() {
		if recover() != nil {
			out = marshal(envelope{Error: &rpcError{"internal_error", "插件内部错误", 500}})
		}
	}()
	ok := func(v any) []byte { return marshal(envelope{OK: true, Result: marshal(v)}) }
	switch method {
	case "plugin.register", "plugin.reconfigure":
		return ok(map[string]any{
			"schema_version": 6,
			"metadata": map[string]any{
				"Name": displayName, "Version": version, "Author": "CLANNAD-Q",
				"GitHubRepository": "https://github.com/CLANNAD-Q/" + id,
				"Logo":             logoDataURL(),
				"ConfigFields":     []any{},
			},
			"capabilities": map[string]bool{"management_api": true},
		})
	case "management.register":
		return ok(map[string]any{"routes": routes, "resources": []map[string]string{
			{"Path": resources + "ui", "Menu": displayName, "Description": "检查认证目录里被误当成账号的文件"},
			{"Path": resources + "app.js"}, {"Path": resources + "style.css"}, {"Path": resources + "mark.svg"},
		}})
	case "management.handle":
		var req request
		if json.Unmarshal(raw, &req) != nil {
			return marshal(envelope{Error: &rpcError{"invalid_request", "无效请求", 400}})
		}
		return ok(s.handle(req))
	case "plugin.quiesce":
		return ok(struct{}{})
	default:
		return marshal(envelope{Error: &rpcError{"unknown_method", "不支持的方法", 404}})
	}
}

func logoDataURL() string {
	mark, _ := web.ReadFile("web/mark.svg")
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(mark)
}

func send(code int, content string, body []byte) response {
	return response{code, http.Header{"Content-Type": {content}, "Cache-Control": {"no-store"}, "X-Content-Type-Options": {"nosniff"}}, body}
}
func reply(code int, v any) response {
	return send(code, "application/json; charset=utf-8", marshal(v))
}
func failure(code int, message string) response {
	return reply(code, map[string]string{"error": message})
}

func (s *service) handle(r request) response {
	if r.Method == http.MethodGet {
		switch r.Path {
		case resources + "ui", resources + "app.js", resources + "style.css", resources + "mark.svg":
			file := strings.TrimPrefix(r.Path, resources)
			if file == "ui" {
				file = "index.html"
			}
			mime := map[string]string{"index.html": "text/html", "app.js": "text/javascript", "style.css": "text/css", "mark.svg": "image/svg+xml"}[file]
			body, err := web.ReadFile("web/" + file)
			if err != nil {
				return failure(500, "页面资源不存在")
			}
			out := send(200, mime+"; charset=utf-8", body)
			if file == "index.html" {
				out.Headers.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
			}
			return out
		}
	}
	for _, rt := range routes {
		if r.Method == rt.Method && r.Path == rt.Path {
			return s.manage(r)
		}
	}
	return failure(404, "没有这个接口")
}

type scanResponse struct {
	scanReport
	DataDir  string `json:"data_dir"`
	Isolated int    `json:"isolated"`
}

func (s *service) scanLocked() (scanResponse, error) {
	report, err := scanAuthDir(s.authDir, s.ignoredSet(), s.now())
	if err != nil {
		return scanResponse{}, err
	}
	return scanResponse{scanReport: report, DataDir: s.dataDir, Isolated: len(s.listIsolated())}, nil
}

func (s *service) manage(r request) response {
	s.mu.Lock()
	defer s.mu.Unlock()
	var in struct {
		IDs     []string `json:"ids"`
		ID      string   `json:"id"`
		Confirm bool     `json:"confirm"`
		Ignore  *bool    `json:"ignore"`
	}
	if r.Method == http.MethodPost && json.Unmarshal(r.Body, &in) != nil {
		return failure(400, "请求内容无效")
	}
	switch r.Path {
	case management + "/scan":
		out, err := s.scanLocked()
		if err != nil {
			return failure(502, "无法读取认证目录")
		}
		return reply(200, out)
	case management + "/isolated":
		return reply(200, map[string]any{"items": s.listIsolated()})
	case management + "/isolate":
		if !in.Confirm || len(in.IDs) == 0 || len(in.IDs) > 200 {
			return failure(400, "需要确认，且一次最多隔离 200 个文件")
		}
		moved, failed, err := s.isolate(in.IDs)
		if err != nil {
			return failure(409, err.Error())
		}
		return reply(200, map[string]any{"isolated": moved, "failed": failed})
	case management + "/restore":
		if err := s.restore(in.ID); err != nil {
			return failure(409, err.Error())
		}
		return reply(200, map[string]any{"restored": 1})
	case management + "/purge":
		if !in.Confirm {
			return failure(400, "永久删除需要确认")
		}
		if err := s.purge(in.ID); err != nil {
			return failure(409, err.Error())
		}
		return reply(200, map[string]any{"purged": 1})
	case management + "/ignore":
		if len(in.IDs) == 0 || len(in.IDs) > 200 || in.Ignore == nil {
			return failure(400, "请求内容无效")
		}
		if err := s.checkDataDir(); err != nil {
			return failure(409, err.Error())
		}
		set := s.ignoredSet()
		for _, id := range in.IDs {
			set[id] = *in.Ignore
		}
		if err := s.saveIgnored(set); err != nil {
			return failure(500, "无法保存忽略列表")
		}
		return reply(200, map[string]any{"ignored": len(in.IDs)})
	}
	return failure(404, "没有这个接口")
}
