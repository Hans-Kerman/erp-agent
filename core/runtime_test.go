package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Hans-Kerman/erp-agent/core"
)

type scriptedModel struct {
	actions []core.Action
	calls   int
}

func (m *scriptedModel) Next(context.Context, []core.Message) (core.Action, error) {
	if m.calls >= len(m.actions) {
		return core.Answer("脚本结束"), nil
	}
	action := m.actions[m.calls]
	m.calls++
	return action, nil
}

type confirmTool struct {
	inputs []string
}

func (t *confirmTool) Name() string { return "confirm" }

func (t *confirmTool) Invoke(_ context.Context, _ core.ToolCall, input *string) core.ToolOutcome {
	if input == nil {
		return core.ToolAskUser("确认执行这个工具？")
	}
	t.inputs = append(t.inputs, *input)
	return core.Completed("工具执行完成")
}

type modelQuestion struct {
	calls int
}

func (m *modelQuestion) Next(context.Context, []core.Message) (core.Action, error) {
	m.calls++
	if m.calls == 1 {
		return core.AskUser("要继续吗？"), nil
	}
	return core.Answer("已继续"), nil
}

func TestRuntimeResumesToolAfterUserReply(t *testing.T) {
	model := &scriptedModel{actions: []core.Action{
		core.CallTool("confirm", json.RawMessage(`{"value":"demo"}`)),
		core.Answer("任务完成"),
	}}
	tool := &confirmTool{}
	rt, err := core.New(model, []core.Tool{tool}, 4)
	if err != nil {
		t.Fatal(err)
	}

	run, err := rt.Start(context.Background(), "执行任务")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := run.State(), core.StateWaiting; got != want {
		t.Fatalf("state = %q, want %q", got, want)
	}
	if got, want := run.Question(), "确认执行这个工具？"; got != want {
		t.Fatalf("question = %q, want %q", got, want)
	}

	if err := run.Reply(context.Background(), "确认"); err != nil {
		t.Fatal(err)
	}
	if got, want := run.State(), core.StateDone; got != want {
		t.Fatalf("state = %q, want %q", got, want)
	}
	if got, want := run.Answer(), "任务完成"; got != want {
		t.Fatalf("answer = %q, want %q", got, want)
	}
	if got, want := tool.inputs, []string{"确认"}; len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("tool inputs = %#v, want %#v", got, want)
	}
}

func TestRuntimeResumesModelAfterUserReply(t *testing.T) {
	model := &modelQuestion{}
	rt, err := core.New(model, nil, 3)
	if err != nil {
		t.Fatal(err)
	}

	run, err := rt.Start(context.Background(), "开始")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := run.State(), core.StateWaiting; got != want {
		t.Fatalf("state = %q, want %q", got, want)
	}

	if err := run.Reply(context.Background(), "继续"); err != nil {
		t.Fatal(err)
	}
	if got, want := run.State(), core.StateDone; got != want {
		t.Fatalf("state = %q, want %q", got, want)
	}
	if got, want := model.calls, 2; got != want {
		t.Fatalf("model calls = %d, want %d", got, want)
	}
}

func TestRuntimeRejectsUnknownTool(t *testing.T) {
	model := &scriptedModel{actions: []core.Action{
		core.CallTool("missing", nil),
	}}
	rt, err := core.New(model, nil, 1)
	if err != nil {
		t.Fatal(err)
	}

	run, err := rt.Start(context.Background(), "开始")
	if err == nil || !errors.Is(err, core.ErrUnknownTool) {
		t.Fatalf("error = %v, want ErrUnknownTool", err)
	}
	if got, want := run.State(), core.StateFailed; got != want {
		t.Fatalf("state = %q, want %q", got, want)
	}
}

func TestRuntimeCancel(t *testing.T) {
	model := &modelQuestion{}
	rt, err := core.New(model, nil, 3)
	if err != nil {
		t.Fatal(err)
	}

	run, err := rt.Start(context.Background(), "开始")
	if err != nil {
		t.Fatal(err)
	}
	run.Cancel()
	if got, want := run.State(), core.StateCanceled; got != want {
		t.Fatalf("state = %q, want %q", got, want)
	}
	if !errors.Is(run.Err(), context.Canceled) {
		t.Fatalf("run error = %v, want context.Canceled", run.Err())
	}
}

func TestRuntimeStopsAtMaxSteps(t *testing.T) {
	model := &scriptedModel{actions: []core.Action{
		core.CallTool("confirm", nil),
		core.CallTool("confirm", nil),
	}}
	tool := &alwaysCompleteTool{}
	rt, err := core.New(model, []core.Tool{tool}, 1)
	if err != nil {
		t.Fatal(err)
	}

	run, err := rt.Start(context.Background(), "开始")
	if err == nil || !errors.Is(err, core.ErrMaxSteps) {
		t.Fatalf("error = %v, want ErrMaxSteps", err)
	}
	if got, want := run.State(), core.StateFailed; got != want {
		t.Fatalf("state = %q, want %q", got, want)
	}
}

type alwaysCompleteTool struct{}

func (alwaysCompleteTool) Name() string { return "confirm" }

func (alwaysCompleteTool) Invoke(context.Context, core.ToolCall, *string) core.ToolOutcome {
	return core.Completed("完成")
}
