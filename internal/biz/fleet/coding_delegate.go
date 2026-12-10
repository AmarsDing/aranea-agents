package fleet

import (
	"context"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"aranea-agents/pkg/apierror"
)

// 工具之间转派：运行台终端里跑的编码任务可以用 fleetctl delegate 把一块活交给另一个编码工具，
// 子任务在父任务当前进度的快照上单独建工作树，结果用 fleetctl delegate-status 读回。
// 派单本身由 agentbridge 服务完成（运行台不认识编码工具登记），这里只做 CLI 入口和权限边界：
// 只有编码角色的终端、只能查自己转派出去的子任务。

// MaxDelegatesPerTask 是一个任务同时在跑的转派子任务上限。
const MaxDelegatesPerTask = 3

// CodingDelegator 由 agentbridge 服务实现。
type CodingDelegator interface {
	Delegate(ctx context.Context, parentTaskID, agentKey, prompt string) (childTaskID string, err error)
	DelegateStatus(ctx context.Context, parentTaskID, childTaskID string) (string, error)
}

// WorkbenchMailReader 为运行台终端与 ACP 编码工具提供只读的工作台收件箱查询能力（严格按任务属主隔离）。
type WorkbenchMailReader interface {
	MailList(ctx context.Context, taskID, workspaceID string, args map[string]string) (string, error)
	MailRead(ctx context.Context, taskID, workspaceID, messageID string) (string, error)
}

type delegatorBox struct{ d CodingDelegator }
type mailReaderBox struct{ r WorkbenchMailReader }

var (
	codingDelegatorPtr     atomic.Pointer[delegatorBox]
	workbenchMailReaderPtr atomic.Pointer[mailReaderBox]
)

// SetCodingDelegator 登记转派实现（nil 清除）；若同时实现了 WorkbenchMailReader 则一并登记。
func SetCodingDelegator(d CodingDelegator) {
	if d == nil {
		codingDelegatorPtr.Store(nil)
		return
	}
	codingDelegatorPtr.Store(&delegatorBox{d: d})
	if mr, ok := any(d).(WorkbenchMailReader); ok {
		SetWorkbenchMailReader(mr)
	}
}

// SetWorkbenchMailReader 登记工作台邮件只读查询实现（nil 清除）。
func SetWorkbenchMailReader(r WorkbenchMailReader) {
	if r == nil {
		workbenchMailReaderPtr.Store(nil)
		return
	}
	workbenchMailReaderPtr.Store(&mailReaderBox{r: r})
}

func (u *Usecase) workbenchMailReader() WorkbenchMailReader {
	if b := workbenchMailReaderPtr.Load(); b != nil {
		return b.r
	}
	return nil
}

func (u *Usecase) cliWorkbenchMail(ctx context.Context, info TerminalInfo, cmd string, args map[string]string) (string, error) {
	r := u.workbenchMailReader()
	if r == nil {
		return "", apierror.Unavailable(domain, "工作台邮件查询服务未就绪")
	}
	if cmd == "mail-read" {
		id := strings.TrimSpace(args["id"])
		if id == "" {
			return "", apierror.BadRequest(domain, "mail-read 需要 --id <邮件 ID>")
		}
		return r.MailRead(ctx, info.TaskID, info.WorkspaceID, id)
	}
	return r.MailList(ctx, info.TaskID, info.WorkspaceID, args)
}

func (u *Usecase) codingDelegator() CodingDelegator {
	if b := codingDelegatorPtr.Load(); b != nil {
		return b.d
	}
	return nil
}

func (u *Usecase) cliDelegate(ctx context.Context, info TerminalInfo, cmd string, args map[string]string) (string, error) {
	d := u.codingDelegator()
	if d == nil {
		return "", apierror.Unavailable(domain, "转派服务未就绪")
	}
	if cmd == "delegate-status" {
		child := strings.TrimSpace(args["task"])
		if child == "" {
			return "", apierror.BadRequest(domain, "delegate-status 需要 --task <任务 id>")
		}
		return d.DelegateStatus(ctx, info.TaskID, child)
	}
	agent, task := strings.TrimSpace(args["agent"]), strings.TrimSpace(args["task"])
	if agent == "" || task == "" {
		return "", apierror.BadRequest(domain, "delegate 需要 --agent <工具 key> 和 --task \"<要它做的事>\"")
	}
	child, err := d.Delegate(ctx, info.TaskID, agent, task)
	if err != nil {
		return "", err
	}
	return "已转派给 " + agent + "，任务 " + child + "。用 fleetctl delegate-status --task " + child + " 查看结果。", nil
}

// ---------- ACP 方式运行的任务：任务级回连令牌 ----------
//
// ACP 任务不在运行台终端里，没有终端令牌。派单时给它的子进程发一个任务级令牌（只能用
// fleetctl delegate / delegate-status），任务结束收回。令牌只在内存里，后端重启即失效
// （ACP 子进程随后端一起结束）。

var (
	taskTokenMu sync.Mutex
	taskTokens  = map[string]string{} // 令牌 → 任务 ID
)

// TaskCLIEnv 给 ACP 方式运行的编码任务发回连令牌，返回要注入子进程的环境变量（回连地址、令牌、
// 把 fleetctl 所在目录放到 PATH 最前）。转派服务没登记或任务 ID 为空时返回 nil。
func (u *Usecase) TaskCLIEnv(taskID string, basePath string) map[string]string {
	if strings.TrimSpace(taskID) == "" || u.codingDelegator() == nil || u.opts.ServerURL == "" {
		return nil
	}
	token := randomToken()
	taskTokenMu.Lock()
	taskTokens[token] = taskID
	taskTokenMu.Unlock()
	env := map[string]string{
		"ARANEA_FLEET_URL":   strings.TrimRight(u.opts.ServerURL, "/") + "/v1/fleet/cli",
		"ARANEA_FLEET_TOKEN": token,
	}
	if u.opts.CLIDir != "" {
		env["PATH"] = u.opts.CLIDir + string(os.PathListSeparator) + basePath
	}
	return env
}

// RevokeTaskTokens 收回任务的全部回连令牌（任务结束时调用）。
func RevokeTaskTokens(taskID string) {
	revokeGatewayKeys("task:" + taskID) // ACP 任务接网关时发的密钥一并作废
	taskTokenMu.Lock()
	defer taskTokenMu.Unlock()
	for tok, id := range taskTokens {
		if id == taskID {
			delete(taskTokens, tok)
		}
	}
}

func taskOfToken(token string) (string, bool) {
	taskTokenMu.Lock()
	defer taskTokenMu.Unlock()
	id, ok := taskTokens[strings.TrimSpace(token)]
	return id, ok
}
