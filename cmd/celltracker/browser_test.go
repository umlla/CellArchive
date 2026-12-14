package main

import (
	"os"
	"path/filepath"
	"testing"
)

// 环境变量为空时，不能拼出相对路径（例如 32 位系统没有 ProgramFiles(x86)）。
func TestBrowserCandidatesSkipEmptyEnv(t *testing.T) {
	// 把所有相关环境变量清空
	for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		t.Setenv(key, "")
	}
	candidates := browserCandidates()
	for _, candidate := range candidates {
		if !filepath.IsAbs(candidate) {
			t.Fatalf("候选路径必须是绝对路径，得到相对路径：%q", candidate)
		}
	}
	t.Logf("空环境变量下的候选数：%d（应为 0）", len(candidates))
}

// 只有部分环境变量存在时，候选路径也要正确。
func TestBrowserCandidatesWithPartialEnv(t *testing.T) {
	dir := t.TempDir()
	// 造一个假的 Edge 安装
	edgeDir := filepath.Join(dir, "Microsoft", "Edge", "Application")
	if err := os.MkdirAll(edgeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	edgeExe := filepath.Join(edgeDir, "msedge.exe")
	if err := os.WriteFile(edgeExe, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("ProgramFiles(x86)", dir)
	t.Setenv("ProgramFiles", "")
	t.Setenv("LOCALAPPDATA", "")

	candidates := browserCandidates()
	found := false
	for _, candidate := range candidates {
		if !filepath.IsAbs(candidate) {
			t.Fatalf("出现相对路径：%q", candidate)
		}
		if candidate == edgeExe {
			found = true
		}
	}
	if !found {
		t.Fatalf("应找到伪造的 Edge：%v", candidates)
	}
	t.Logf("找到的候选：%v", candidates)
}

// 候选只包含真实存在的文件（不存在的不该出现）。
func TestBrowserCandidatesOnlyExisting(t *testing.T) {
	for _, candidate := range browserCandidates() {
		if !fileExists(candidate) {
			t.Fatalf("候选路径不存在却被返回：%q", candidate)
		}
	}
}
