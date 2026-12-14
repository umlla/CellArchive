package app

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// 数据目录相关：让不熟悉路径的用户也能找到、打开数据文件夹。

// dataMode 说明当前数据存在哪里，用于在界面上直接告诉用户。
func dataMode(cfg *Config) (mode, label string) {
	if envTrim("CELLTRACKER_HOME") != "" {
		return "custom", "自定义位置（环境变量 CELLTRACKER_HOME）"
	}
	if dir := exeDir(); dir != "" && fileExists(filepath.Join(dir, portableMarker)) {
		return "portable", "便携模式（数据在程序文件夹里，整个文件夹拷走即可）"
	}
	if userDir := userConfigDir(); userDir != "" && samePath(cfg.BaseDir, userDir) {
		return "user", "用户数据目录（推荐，升级程序不会丢数据）"
	}
	return "app", "程序文件夹"
}

// openInFileManager 在系统文件管理器里打开指定目录。
func openInFileManager(dir string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("explorer", dir)
	case "darwin":
		command = exec.Command("open", dir)
	default:
		command = exec.Command("xdg-open", dir)
	}
	return command.Start()
}

// handleOpenDataDir 打开数据目录，返回路径与模式说明。
func (a *App) handleOpenDataDir(w http.ResponseWriter, r *http.Request) {
	dir := a.cfg.BaseDir
	if dir == "" {
		dir = filepath.Dir(a.cfg.DBPath)
	}
	mode, label := dataMode(a.cfg)
	if err := openInFileManager(dir); err != nil {
		// 打不开不算致命错误：把路径告诉用户，让他自己复制
		writeJSON(w, http.StatusOK, map[string]any{
			"opened":    false,
			"path":      dir,
			"mode":      mode,
			"mode_text": label,
			"message":   fmt.Sprintf("无法自动打开文件夹，请手动打开：%s", dir),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"opened":    true,
		"path":      dir,
		"mode":      mode,
		"mode_text": label,
		"message":   "已打开数据文件夹",
	})
}

func envTrim(key string) string {
	return strings.TrimSpace(os.Getenv(key))
}
