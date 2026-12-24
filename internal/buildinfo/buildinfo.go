// Package buildinfo 由 -ldflags 注入版本信息。
package buildinfo

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"
)

//go:embed host.json
var hostJSON string

// HostContract describes the extension hooks compiled into this server.
// Packaging and source consumers read the same tracked host.json.
type HostContract struct {
	HostAPI      string   `json:"hostApi"`
	GameVersion  string   `json:"gameVersion"`
	Capabilities []string `json:"capabilities"`
}

// Host returns a private snapshot for a new process metrics server.
func Host() HostContract {
	var h HostContract
	if err := json.Unmarshal([]byte(hostJSON), &h); err != nil {
		panic(err) // malformed embedded build input
	}
	return h
}

var (
	Version   = "dev"
	GitCommit = "unknown"
	BuildTime = "unknown"
	// SourceDir 是产出该二进制的检出目录（ldflags 注入）。
	// 本仓多个 worktree 共用同一个 bin/，只靠版本号无法区分
	// 「这份 exe 是哪个检出构建的」。
	SourceDir = "unknown"
	// BuildTs 为 UTC 构建时间（yyyyMMddHHmmss），由 ldflags 注入，
	// 是版本更新检测用的可比键；"0" 表示未知（dev 构建）。
	BuildTs = "0"
	// 可选的增强层身份由构建方注入，不能覆盖服务端版本和源码提交。
	OverlayCommit string
	OverlayAPI    string
)

// MetricLabels 返回 rf4_build_info 会带的四个标签值。
// launcher 用它比对「磁盘上的二进制」与「内存里跑的二进制」。
func MetricLabels() (version, buildts, commit, source string) {
	return Version, BuildTs, GitCommit, SourceDir
}

// ParseMetric 从 /metrics 文本里取 rf4_build_info 的标签。
//
// 进程自报的身份比读磁盘文件可靠：bin/ 被别的构建覆盖后，磁盘上是新文件，
// 内存里跑的仍是旧代码，只有进程自己吐出的标签能回答「你现在跑的是谁」。
//
// 返回 ok=false 表示读不到带版本的指标（老构建或端口不通）。
func ParseMetric(text string) (version, buildts, commit, source string, ok bool) {
	for _, line := range strings.Split(text, "\n") {
		body, found := strings.CutPrefix(line, "rf4_build_info{")
		if !found {
			continue
		}
		labels := map[string]string{}
		for {
			key, rest, found := strings.Cut(body, "=")
			if !found {
				break
			}
			// 标签值本身可以带逗号，先读完整的引号串再找分隔符。
			rest = strings.TrimSpace(rest)
			quoted, err := strconv.QuotedPrefix(rest)
			if err != nil || quoted[0] != '"' {
				break
			}
			value, err := strconv.Unquote(quoted)
			if err != nil {
				break
			}
			labels[strings.TrimSpace(key)] = value
			tail, comma := strings.CutPrefix(strings.TrimSpace(rest[len(quoted):]), ",")
			body = strings.TrimSpace(tail)
			if strings.HasPrefix(body, "}") && labels["version"] != "" {
				return labels["version"], labels["buildts"], labels["commit"], labels["source"], true
			}
			if !comma {
				break
			}
		}
	}
	return "", "", "", "", false
}
