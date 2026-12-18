package main

import (
	"os"
	"path/filepath"
	"strings"
)

func expandHome(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if trimmed == "~" {
				return home
			}
			return filepath.Join(home, trimmed[2:])
		}
	}
	return trimmed
}

// authDirFromConfig reads the top-level `auth-dir:` of a CLIProxyAPI config.
func authDirFromConfig(path string) string {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() > 1<<20 {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], "\r")
		if !strings.HasPrefix(line, "auth-dir:") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(line, "auth-dir:"))
		switch value {
		case ">", ">-", ">+", "|", "|-", "|+":
			var parts []string
			for i+1 < len(lines) {
				next := strings.TrimRight(lines[i+1], "\r")
				if strings.TrimSpace(next) == "" {
					i++
					continue
				}
				if next[0] != ' ' && next[0] != '\t' {
					break
				}
				parts = append(parts, strings.TrimSpace(next))
				i++
			}
			value = strings.Join(parts, " ")
		default:
			if j := strings.Index(value, " #"); j >= 0 {
				value = value[:j]
			}
			value = strings.TrimSpace(value)
			value = strings.Trim(value, `"'`)
		}
		if value == "" {
			continue
		}
		value = expandHome(value)
		if !filepath.IsAbs(value) {
			value = filepath.Join(filepath.Dir(path), value)
		}
		return filepath.Clean(value)
	}
	return ""
}

// configCandidates lists the config files of the host process: the -config
// argument CLIProxyAPI was started with, then ./config.yaml.
func configCandidates() []string {
	var out []string
	if raw, err := os.ReadFile("/proc/self/cmdline"); err == nil {
		args := strings.Split(string(raw), "\x00")
		for i, arg := range args {
			switch {
			case (arg == "-config" || arg == "--config") && i+1 < len(args):
				out = append(out, args[i+1])
			case strings.HasPrefix(arg, "-config="):
				out = append(out, strings.TrimPrefix(arg, "-config="))
			case strings.HasPrefix(arg, "--config="):
				out = append(out, strings.TrimPrefix(arg, "--config="))
			}
		}
	}
	return append(out, "config.yaml")
}

// resolveAuthDir finds the directory CLIProxyAPI loads credentials from:
// OMC_AUTH_GUARD_AUTH_DIR, then the host config's auth-dir, then ~/.cli-proxy-api.
func resolveAuthDir() string {
	if v := strings.TrimSpace(os.Getenv("OMC_AUTH_GUARD_AUTH_DIR")); v != "" {
		return expandHome(v)
	}
	for _, path := range configCandidates() {
		if dir := authDirFromConfig(path); dir != "" {
			return dir
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".cli-proxy-api")
	}
	return ""
}

// resolveDataDir is where isolated files and the plugin state live. It must be
// outside the auth dir, otherwise CPA would scan the isolated copies again.
func resolveDataDir() string {
	if v := strings.TrimSpace(os.Getenv("OMC_AUTH_GUARD_DATA_DIR")); v != "" {
		if abs, err := filepath.Abs(expandHome(v)); err == nil {
			return abs
		}
		return expandHome(v)
	}
	if info, err := os.Stat("plugins"); err == nil && info.IsDir() {
		if abs, err := filepath.Abs(filepath.Join("plugins", id)); err == nil {
			return abs
		}
	}
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, id)
	}
	return filepath.Join(os.TempDir(), id)
}

func insideDir(child, parent string) bool {
	rel, err := filepath.Rel(filepath.Clean(parent), filepath.Clean(child))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
