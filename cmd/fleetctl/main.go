// fleetctl 是运行台编排里 agent 用的命令行：协调者用它建任务、派 worker、读收件箱，
// worker 用它汇报结果、提问。它只在运行台起的终端里可用——终端环境里注入了
// ARANEA_FLEET_URL（回连地址）与 ARANEA_FLEET_TOKEN（该终端独有的令牌）。
//
// 用法：fleetctl <命令> [--键 值 ...]   例：fleetctl report --outcome succeeded --body "done"
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const usage = `fleetctl <命令> [--键 值 ...]

协调者：task-create  worker-start [--runner ID]  runners  status  check [--all]  worker-read  send  answer  worker-stop  done
worker：report  ask [--human]  check  status  checkpoint [--status S --comment C | --read]
钩子：hook-status --status working|needs_input|done|idle [--detail D]   （或 --source claude --stdin / --source codex --payload JSON，由运行台注入）
编码任务：report  checkpoint  delegate  delegate-status
编码记忆：memory --query "<报错首行、文件或函数名>"   查本仓库同类问题的已验证修法
工作台邮箱：mail-list [--today] [--unread] [--query "<关键词>"] [--limit 20]  |  mail-read --id <邮件ID>

示例：
  fleetctl task-create --title "补单测" --spec "给 office 模块补单元测试，覆盖率 ≥80%"
  fleetctl worker-start --task task_xxx --agent codex
  fleetctl report --outcome succeeded --body "已补 12 个用例" --files "a_test.go,b_test.go"`

func main() {
	if len(os.Args) < 2 || os.Args[1] == "-h" || os.Args[1] == "--help" || os.Args[1] == "help" {
		fmt.Println(usage)
		return
	}
	url, token := os.Getenv("ARANEA_FLEET_URL"), os.Getenv("ARANEA_FLEET_TOKEN")
	if os.Args[1] == "hook-status" {
		hookStatus(url, token, os.Args[2:])
		return
	}
	if url == "" || token == "" {
		fail("fleetctl 只能在运行台起的终端里使用（缺少 ARANEA_FLEET_URL / ARANEA_FLEET_TOKEN）")
	}
	args, err := parseArgs(os.Args[2:])
	if err != nil {
		fail(err.Error())
	}
	command := os.Args[1]
	host := os.Getenv("ARANEA_FLEET_REMOTE_HOST")
	var requestBody any = map[string]any{"cmd": command, "args": args}
	if host != "" {
		if command != "ask" && command != "check" && command != "status" {
			fail("远端 Worker 可调用 ask、check 或 status，完成结果由 Runner 收集。")
		}
		requestBody = map[string]any{
			"host_id": host, "generation": os.Getenv("ARANEA_FLEET_REMOTE_GENERATION"),
			"task_id": os.Getenv("ARANEA_FLEET_REMOTE_TASK"), "dispatch_id": os.Getenv("ARANEA_FLEET_REMOTE_DISPATCH"),
			"action": command, "args": args,
		}
	}
	body, _ := json.Marshal(requestBody)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		fail(err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		fail("连接运行台失败：" + err.Error())
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out struct {
		OK     bool   `json:"ok"`
		Output string `json:"output"`
		Error  string `json:"error"`
	}
	if json.Unmarshal(raw, &out) != nil {
		fail(fmt.Sprintf("运行台返回了无法解析的结果（HTTP %d）：%s", resp.StatusCode, strings.TrimSpace(string(raw))))
	}
	if !out.OK && (host == "" || resp.StatusCode != http.StatusOK) {
		fail(out.Error)
	}
	fmt.Println(out.Output)
}

// hookStatus 是编码命令行钩子调用的状态回报：不打印任何东西（Claude 会把某些钩子的输出当成上下文）、
// 最多等 3 秒、无论成败都以 0 退出（非 0 会让 agent 显示错误，Stop 钩子退出 2 还会阻止它停下）。
// --stdin 时从标准输入读钩子数据（Claude），--payload 带在参数里（Codex 的 notify 会把 JSON 追加为最后一个参数）。
func hookStatus(url, token string, raw []string) {
	if url == "" || token == "" {
		return
	}
	args, err := parseArgs(raw)
	if err != nil {
		return
	}
	if args["stdin"] == "true" {
		data, _ := io.ReadAll(io.LimitReader(os.Stdin, 256<<10))
		delete(args, "stdin")
		args["payload"] = string(data)
	}
	body, _ := json.Marshal(map[string]any{"cmd": "hook-status", "args": args})
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req); err == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}
}

// parseArgs 支持 --k v 与 --k=v；值缺省视为 "true"。
func parseArgs(in []string) (map[string]string, error) {
	out := map[string]string{}
	for i := 0; i < len(in); i++ {
		a := in[i]
		if !strings.HasPrefix(a, "--") {
			return nil, fmt.Errorf("参数要写成 --键 值，无法识别：%s", a)
		}
		k := strings.TrimPrefix(a, "--")
		if j := strings.Index(k, "="); j >= 0 {
			out[k[:j]] = k[j+1:]
			continue
		}
		if i+1 < len(in) && !strings.HasPrefix(in[i+1], "--") {
			out[k] = in[i+1]
			i++
		} else {
			out[k] = "true"
		}
	}
	return out, nil
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "fleetctl: "+msg)
	os.Exit(1)
}
