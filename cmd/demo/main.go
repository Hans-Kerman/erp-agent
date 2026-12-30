package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Hans-Kerman/erp-agent/core"
)

type demoModel struct {
	calls int
}

func (m *demoModel) Next(context.Context, []core.Message) (core.Action, error) {
	m.calls++
	if m.calls == 1 {
		return core.CallTool("send_task", json.RawMessage(`{"employee":"小王","task":"核对报价"}`)), nil
	}
	return core.Answer("任务已发送。"), nil
}

type sendTaskTool struct{}

func (sendTaskTool) Name() string { return "send_task" }

func (sendTaskTool) Invoke(_ context.Context, call core.ToolCall, userInput *string) core.ToolOutcome {
	if userInput == nil {
		return core.ToolAskUser("准备给小王发送“核对报价”，确认发送吗？")
	}
	if *userInput != "确认" {
		return core.ToolFailed(fmt.Errorf("用户未确认发送：%s", *userInput))
	}
	return core.Completed("已发送给小王")
}

func main() {
	rt, err := core.New(&demoModel{}, []core.Tool{sendTaskTool{}}, 4)
	if err != nil {
		panic(err)
	}

	run, err := rt.Start(context.Background(), "给负责报价的员工派一个任务")
	if err != nil {
		panic(err)
	}
	fmt.Printf("首次运行：state=%s, question=%q\n", run.State(), run.Question())

	if err := run.Reply(context.Background(), "确认"); err != nil {
		panic(err)
	}
	fmt.Printf("恢复运行：state=%s, answer=%q\n", run.State(), run.Answer())
}
