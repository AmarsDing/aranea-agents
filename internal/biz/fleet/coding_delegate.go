package fleet

import (
	"context"
	"strings"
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

type delegatorBox struct{ d CodingDelegator }

var codingDelegatorPtr atomic.Pointer[delegatorBox]

// SetCodingDelegator 登记转派实现（nil 清除）。
func SetCodingDelegator(d CodingDelegator) {
	if d == nil {
		codingDelegatorPtr.Store(nil)
		return
	}
	codingDelegatorPtr.Store(&delegatorBox{d: d})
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
